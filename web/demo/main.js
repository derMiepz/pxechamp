// Puts the server of the demo in the place of the real one, before the web UI asks for anything: fetch, EventSource and
// WebSocket for /api. Links and pictures get the path below which the demo lives.
import { base } from 'virtual:demo-base';
import { Problem, answer, server } from './answers.js';

const real = globalThis.fetch.bind(globalThis);

globalThis.fetch = async (url, options = {}) => {
	if (typeof url !== 'string' || !url.startsWith('/api/')) return real(url, options);
	return respond(Response, options.method, url, options.body);
};
async function respond(Response, method = 'GET', url, body, token) {
	const json = (body, status, type) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': type } });
	await new Promise((done) => setTimeout(done, 60 + Math.random() * 90));
	try {
		const said = await answer(method, url, body instanceof FormData ? body.get('file') : body && JSON.parse(body), token);
		return said === undefined ? new Response(null, { status: 204 }) : typeof said === 'string' ? new Response(said, { headers: { 'Content-Type': 'text/plain; charset=utf-8' } }) : json(said, 200, 'application/json');
	} catch (e) {
		if (!(e instanceof Problem || e instanceof SyntaxError)) throw e;
		const { status = 400, detail = 'the request is not valid JSON', errors } = e;
		return json({ title: 'Demo', status, detail, errors }, status, 'application/problem+json');
	}
}

// An upload of an ISO or for the UEFI Shell: some seconds of progress, but the file is not read and goes nowhere
globalThis.XMLHttpRequest = class {
	upload = {};
	status = 0;
	statusText = '';
	responseText = '';
	open(method, url) {
		if (!url.startsWith('/api/')) throw new Error('not in the demo');
		Object.assign(this, { method, url });
	}
	send(file) {
		const steps = 50 + Math.random() * 30;
		let n = 0;
		this.timer = setInterval(async () => {
			this.upload.onprogress?.({ loaded: Math.min(file.size, Math.round((file.size * ++n) / steps)) });
			if (n < steps) return;
			clearInterval(this.timer);
			const r = await respond(Response, this.method, this.url, JSON.stringify({ size: file.size }));
			Object.assign(this, { status: r.status, statusText: r.statusText, responseText: await r.text() });
			this.onload?.();
		}, 150);
	}
	abort() {
		clearInterval(this.timer);
		this.onabort?.();
	}
};

// the API reference is a page of its own in a frame (ApiReference.svelte): its requests come here, too
globalThis.demoFrame = (frame) => {
	const real = frame.fetch.bind(frame);
	frame.fetch = async (...args) => {
		const r = new frame.Request(...args), url = new URL(r.url);
		if (url.origin !== location.origin || !url.pathname.startsWith('/api/')) return real(...args);
		return respond(frame.Response, r.method, url.pathname + url.search, await r.text(), r.headers.get('Authorization')?.match(/^Bearer +(.*)/i)?.[1].trim());
	};
};
const frame = HTMLIFrameElement.prototype.setAttribute;
HTMLIFrameElement.prototype.setAttribute = function (name, value) {
	if (name === 'srcdoc') value = value.replace('<head>', '<head><script>parent.demoFrame(window)</script>').replaceAll(`${location.origin}/openapi.yaml`, `${location.origin}${base}/openapi.yaml`);
	frame.call(this, name, value);
};

const RealEvents = globalThis.EventSource;
globalThis.EventSource = class extends EventTarget {
	static CLOSED = RealEvents.CLOSED;
	readyState = 1;
	constructor() {
		super();
		this.tell = (kind, data) => this.dispatchEvent(new MessageEvent(kind, { data: JSON.stringify(data) }));
		server.listeners.add(this.tell);
		this.ping = setInterval(() => this.tell('ping', {}), 10_000);
		queueMicrotask(() => this.readyState === 1 && this.tell('open', {}));
	}
	close() {
		this.readyState = 2;
		clearInterval(this.ping);
		server.listeners.delete(this.tell);
	}
};

// the screen of a machine, or a console on it
globalThis.WebSocket = class {
	static OPEN = 1;
	readyState = 0;
	bufferedAmount = 0;
	constructor(url) {
		const [, mac, kind] = new URL(url).pathname.match(/clients\/([^/]+)\/(\w+)$/);
		this.m = server.machine(decodeURIComponent(mac));
		setTimeout(() => {
			if (this.readyState) return;
			this.readyState = 1;
			this.onopen?.();
			kind === 'shell' ? this.console() : kind === 'file' ? this.file(new URL(url).searchParams) : this.screen();
		}, 80);
	}
	say(data) {
		if (this.readyState === 1) this.onmessage?.({ data });
	}
	console() {
		const system = this.m.view;
		if (!system?.open) return this.end();
		this.shell = system.open((t) => this.say(new TextEncoder().encode(t).buffer), () => setTimeout(() => this.end(), 300));
	}
	// a file for it: it only looks as if it went there
	file(what) {
		this.copy = { size: +what.get('size'), done: 0, path: `${this.m.view.home ?? '/root'}/${what.get('name')}` };
		this.copied(0);
	}
	copied(n) {
		const { copy } = this;
		copy.done += n;
		setTimeout(() => this.say(JSON.stringify(copy.done < copy.size ? { done: copy.done } : { done: copy.done, path: copy.path })), 25);
	}
	screen() {
		this.free = true; // the page has drawn the last picture
		this.m.sockets.add(this);
		this.show();
	}
	show() {
		const view = this.m.view;
		if (view !== this.view) (this.view = view), (this.seen = this.said = null);
		const screen = view && view.show(), picture = !!screen?.linux?.graphics;
		if (picture && !this.picture) this.seen = null; // a new canvas on the page
		this.picture = picture;
		if (screen?.linux && !screen.linux.windows) (screen.linux.login = this.login()), (screen.linux.files = !this.m.install);
		const now = JSON.stringify(screen);
		if (now !== this.said) this.say((this.said = now));
		if (!picture || !this.free) return;
		const tiles = view.tiles(this.seen);
		if (!tiles) return;
		this.seen = view.pix;
		this.free = false;
		this.say(tiles.buffer);
	}
	login = () => (this.sshLogin ??= { user: this.m.mac.replaceAll(':', ''), host: '192.0.2.2', port: '2222', password: 'only-a-demo', fingerprint: 'SHA256:DemoDemoDemoDemoDemoDemoDemoDemoDemoDemo002' });
	send(data) {
		if (this.shell) return typeof data !== 'string' && this.shell.key(new TextDecoder().decode(data));
		if (this.copy) return this.copied(data.byteLength);
		if (typeof data !== 'string') return this.view?.input?.(data);
		if (!this.free) (this.free = true), this.show();
	}
	end() {
		if (this.readyState > 1) return;
		this.close();
		this.onclose?.();
	}
	close() {
		this.readyState = 3;
		this.m.sockets.delete(this);
	}
};

// A link of the web UI starts at /: here that is below base
const below = (path) => path?.startsWith('/') && !path.startsWith('//') && !(path + '/').startsWith(base + '/');
function links(node) {
	for (const a of [...(node.matches?.('a[href]') ? [node] : []), ...(node.querySelectorAll?.('a[href]') ?? [])]) {
		const href = a.getAttribute('href');
		if (/^\/api\/(log|clients\/.*\/messages)$/.test(href)) answer('GET', href).then((t) => a.setAttribute('href', URL.createObjectURL(new Blob([t], { type: 'text/plain;charset=utf-8' }))));
		else if (below(href)) a.setAttribute('href', base + href);
	}
}
new MutationObserver((changes) => {
	for (const c of changes) c.type === 'attributes' ? links(c.target) : c.addedNodes.forEach(links);
}).observe(document, { subtree: true, childList: true, attributes: true, attributeFilter: ['href'] });

const set = HTMLImageElement.prototype.setAttribute;
HTMLImageElement.prototype.setAttribute = function (name, value) {
	if (name !== 'src' || !String(value).startsWith('/api/')) return set.call(this, name, value);
	this.wanted = value;
	answer('GET', value).then((url) => this.wanted === value && set.call(this, name, url));
};
