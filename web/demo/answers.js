// The server of the demo: it answers what api.go answers, from what is in this page. A reload starts anew.
import start from 'virtual:demo-state'; // GET /api/state and /api/v1/images of a new installation, and the version of each image (TestDemoState)
import { windowsKeymaps } from '../src/lib/keymaps.js';
import { Machine } from './machine.js';
import { devices, driverPacks, fillMachines, images, isoID, isos, keymaps, keys, messages, scripts, serverLog, dosFiles, shellFiles, sizes } from './made-up.js';

const wait = (ms) => new Promise((done) => setTimeout(done, ms));
const found = (s, list) => ({ network: '192.0.2.0/24', again: 30_000, devices: list.filter((d) => !s.machines.some((m) => m.mac === d.mac)).map(({ gone = 0, ...d }) => ({ ...d, last_seen: ago(gone) })) });
const now = () => new Date().toISOString();
const ago = (minutes) => new Date(Date.now() - minutes * 60_000).toISOString();
const pictures = import.meta.glob(['../../splash/*.png', '!**/card.png'], { eager: true, query: '?url', import: 'default' });

// the keyboard of a language, as winKeyboards in wininstall.go: mostly its region
const keymapOf = (language = '') => windowsKeymaps.find((k) => k !== 'us' && k === (language === 'es-mx' ? 'latam' : language.split('-').pop()));

export class Problem extends Error {
	constructor(status, detail, errors) {
		super(detail);
		Object.assign(this, { status, detail, errors });
	}
}
// { field: text } of what is wrong with a form
function refuse(errors) {
	const list = Object.entries(errors).filter(([, detail]) => detail);
	if (list.length) throw new Problem(400, 'the form has errors', list.map(([field, detail]) => ({ field, detail })));
}
const HOST = /^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$/, USER = /^[a-z_][a-z0-9_-]{0,31}$/;
const ip4 = (s) => /^(\d{1,3}\.){3}\d{1,3}$/.test(s) && s.split('.').every((n) => n < 256);
const badUser = (u) => !USER.test(u) && 'the user takes only small letters, digits, - and _, and starts with a letter';
const badPassword = (p) => p && p.length < 8 && 'the password needs at least 8 characters';

class Server {
	listeners = new Set();
	queue = [];
	keymaps = keymaps;
	loggedIn = true;
	uploads = new Map(); // splash pictures of this visit
	tokens = [
		{ id: 1, name: 'Home Assistant', kind: 'control', created_at: ago(41 * 1440), expires_at: null, last_used: ago(3) },
		{ id: 2, name: 'monitoring', kind: 'read', created_at: ago(88 * 1440), expires_at: ago(-2 * 1440), last_used: ago(26 * 60) }
	];
	constructor() {
		const { versions, signed, language_names, ...state } = structuredClone(start);
		this.state = state;
		this.languageNames = language_names;
		this.versions = versions;
		Object.assign(state, { free: 61.4e9, total: 124e9, logs: 1.3e6, secure_boot_key: '4F 1C 88 02 D3 7A 5E 90 B6 21 0C F4 A8 33 6D 17 E2 59 C0 7B' });
		Object.assign(state.server, { listen: ':7930', data: '/var/lib/pxechamp', pxe: true, base: 'http://192.0.2.2:7930', interfaces: ['eth0', 'eth1'], net: { interface: 'eth0', ip: '192.0.2.2', source: 'route' } });
		Object.assign(state.settings, { menu_timeout: 30, zero_touch: true, zero_touch_hours: 24 });
		state.build.version = '1.4.1';
		this.newer = { version: '1.4.2', url: 'https://github.com/wubbl0rz/pxechamp/releases', by: 'web', command: '', busy: false, error: '' };
		const missing = Object.keys(images).filter((id) => !state.images.some((e) => e.id === id));
		if (missing.length) throw new Error(`no such image: ${missing}`);
		for (const e of state.images) {
			e.secure_boot = signed.includes(e.id);
			const on = images[e.id];
			if (on) Object.assign(e, { enabled: true, status: 'ok' }, e.downloads && { version: on.version ?? versions[e.files], size: on.size, installed_at: ago(on.days * 1440), checked_at: ago(130) }, on.set);
			if (on && e.languages) e.added = [{ id: e.id, language: e.language, name: language_names[e.language], version: e.version, size: e.size, status: 'ok', error: '', progress: null, installed_at: e.installed_at, checked_at: e.checked_at }];
		}
		this.together();
		for (const s of this.entry('quick-install').systems) if (['debian-13', 'almalinux-10', 'ubuntu-server-26-04-lts'].includes(s.id)) Object.assign(s, { picked: true, installed_at: ago(2 * 1440) });
		this.toolFiles = { 'uefi-shell': structuredClone(shellFiles), freedos: structuredClone(dosFiles) };
		this.driverPacks = structuredClone(driverPacks);
		state.isos = [];
		for (const iso of isos) this.addISO(...iso);
		this.defaults = { user: '', keys: '', keymap: 'us', timezone: '', zones: Intl.supportedValuesOf('timeZone'), saved: false, scripts, key_list: keys, windows: { user: '', keymap: '', timezone: '' } };
		this.machines = [];
		fillMachines(this, (facts) => {
			const m = new Machine(this, facts);
			this.machines.push(m);
			return m;
		});
	}
	send(kind, data) {
		for (const l of this.listeners) l(kind, data);
	}
	entry(id) {
		return this.state.images.find((e) => e.id === id || e.added?.some((l) => l.id === id));
	}
	machine(mac) {
		const m = this.machines.find((m) => m.mac === mac.toLowerCase());
		if (!m) throw new Problem(404, `no machine ${mac}`);
		return m;
	}
	label = (e) => (e.version && (e.added ? e.added.length === 1 : e.files === e.id && !e.always) ? `${e.name} ${e.version}` : e.name);
	menu = (arch) => this.state.images.filter((e) => e.enabled && (!e.downloads || e.version) && e.arch.includes(arch));
	// what an id of the menu starts
	target(id, arch) {
		const [name] = id.split('/'), entry = this.entry(name);
		if (!entry) return { label: id, problem: 'is no longer in the menu' };
		const variant = [...(entry.variants ?? []), ...(entry.advanced ?? [])].find((v) => v.id === id);
		return { entry, variant, label: this.label(entry) + (variant ? ' · ' + variant.label : ''), problem: !entry.enabled ? 'is not in the menu' : entry.downloads && !entry.version ? 'is not downloaded yet' : arch && !entry.arch.includes(arch) ? `does not boot on ${{ bios: 'BIOS', efi: 'UEFI' }[arch]}` : '' };
	}

	// what Windows Unattended asks for (winSystems in wininstall.go), id: of the image, or of one of its languages
	windowsOffer(id) {
		const e = this.entry(id), d = this.defaults, server = e.tags.includes('server'), iso = this.state.isos.find((i) => i.id === id);
		const names = iso ? iso.editions.map((n) => `${e.name} ${n}`) : server ? ['Standard', 'Datacenter'].flatMap((n) => [`${e.name} ${n} Evaluation`, `${e.name} ${n} Evaluation (Desktop Experience)`]) : [e.name];
		return { systems: names.map((n) => ({ id: n, label: n })), image: names.length === 1 ? names[0] : iso ? '' : names[1], windows: { server, keymap: keymapOf(e.added?.find((l) => l.id === id).language) },
			keymaps: windowsKeymaps.toSorted(), zones: Intl.supportedValuesOf('timeZone'), defaults: { user: server ? 'Administrator' : d.windows.user, keymap: d.windows.keymap, timezone: d.windows.timezone, answer_files: d.answer_files } };
	}
	// what can install itself (planSystems in zerotouch.go), name: without its kind
	planSystems() {
		const linux = this.entry('quick-install').systems.filter((y) => y.picked && y.installed_at).map((y) => ({ next: 'quick-install', image: y.file.replace('.qcow2', ''), name: y.name, label: `${y.name} (Quick install)`, keymaps: this.keymaps }));
		const full = (e, said, name) => (!said ? name : name === e.name ? name + said : `${e.name}${said}: ${name}`); // nameSystems
		const windows = this.state.images.flatMap((e) => (e.variants ?? []).filter((v) => v.id.endsWith('/unattended') && !this.target(v.id).problem).flatMap(({ id: next }) => {
			const id = next.split('/')[0], o = this.windowsOffer(id), { windows, keymaps } = o, said = e.added?.filter((l) => l.version).length > 1 ? ' ' + e.added.find((l) => l.id === id).name : '';
			const rank = (y) => (y.id === o.image ? 0 : / Pro$/.test(y.id) ? 1 : 2); // likelyFirst
			return [...o.systems.toSorted((a, b) => rank(a) - rank(b)).map((y) => ({ next, image: y.id, name: full(e, said, y.label), label: `${full(e, said, y.label)} (Unattended)`, arch: e.arch, windows, keymaps })),
				...(this.defaults.answer_files ?? []).map((f) => ({ next, image: `file:${f.id}`, name: `${e.name}${said} (Unattended, ${f.name})`, label: `${e.name}${said} (Unattended, ${f.name})`, arch: e.arch, windows, keymaps, ...(f.disks.length === 1 ? { disk: f.disks[0] } : { bad: 'it has to name one disk' }) }))];
		}));
		return [...linux, ...windows];
	}

	// --- downloads: one after the other, 10 to 20 seconds each ---
	update(ids) {
		for (const files of new Set(ids)) {
			if (this.queue.includes(files)) continue;
			this.queue.push(files);
			this.users(files).forEach((e) => Object.assign(e, { status: 'queued', progress: null }));
		}
		this.together();
		this.send('images', null);
		this.working ??= this.work().finally(() => (this.working = null));
	}
	users(files) {
		const language = this.state.images.flatMap((e) => e.added ?? []).find((l) => l.id === files);
		return language ? [language] : this.state.images.filter((e) => e.files === files && e.enabled && !e.added);
	}
	filesOf = (e) => e.added?.map((l) => l.id) ?? [e.files];
	// a Windows in one more language, each has a download of its own (languages.go)
	speak(e, language) {
		e.added ??= [];
		if (e.added.some((l) => l.language === language)) return;
		const id = e.added.some((l) => l.id === e.id) ? `${e.id}.${language}` : e.id;
		e.added.splice(id === e.id ? 0 : e.added.length, 0, { id, language, name: this.languageNames[language], version: '', size: 0, status: 'queued', error: '', progress: null });
		e.enabled = true;
		this.update([id]);
	}
	// what the languages are as one image
	together() {
		const news = ['updating', 'queued', 'failed', 'ok'];
		for (const e of this.state.images.filter((e) => e.added)) {
			const there = e.added.filter((l) => l.version), first = e.added.toSorted((a, b) => news.indexOf(a.status) - news.indexOf(b.status))[0];
			const { status, progress, error, id: files } = first;
			const last = (key) => there.map((l) => l[key]).sort().at(-1) ?? null;
			Object.assign(e, { status, progress, error, files, language: e.added[0].language, version: there[0]?.version ?? '', size: there.reduce((n, l) => n + l.size, 0), installed_at: last('installed_at'), checked_at: last('checked_at') });
			e.variants = (there.length ? there : [e]).flatMap((l) => ['Setup', 'Unattended'].map((v) => ({ id: `${l.id}/${v.toLowerCase()}`, label: there.length > 1 ? `${l.name} (${v})` : v })));
		}
	}
	async work() {
		await wait(400);
		while (this.queue.length) {
			await this.download(this.queue[0]);
			this.queue.shift();
		}
	}
	async download(files) {
		const main = this.entry(files), users = () => this.users(files);
		const news = (p) => {
			users().forEach((e) => Object.assign(e, { status: 'updating', progress: { id: files, ...p } }));
			this.together();
			this.send('progress', { id: files, ...p });
		};
		const gone = () => !users().length;
		const old = users()[0]?.version ?? '', language = users()[0]?.language, next = main.added ? this.versions[main.id] + (language === 'en-us' ? '' : `-${language}`) : this.versions[files];
		news({ phase: 'resolving', done: 0, total: 0 });
		await wait(1100);
		const home = files === 'quick-install' && users().find((e) => e.id === 'home-assistant'); // the system that is an image of its own
		const missing = files === 'quick-install' ? main.systems.filter((s) => s.picked && !s.installed_at) : [];
		if (home && !home.installed_at) missing.push({ file: 'homeassistant.img.xz', size: home.download_size, picked: true });
		const parts = missing.length ? missing.map((s) => ({ file: s.file, size: s.size, system: s })) : old === next ? [] : [{ size: main.download_size || main.size || images[files]?.size || sizes[files] || 6e8 + ((files.length * 7919) % 23) * 1e8 }];
		for (const p of parts) {
			const steps = Math.round((10 + Math.random() * 8) * 5);
			for (let n = 0; n <= steps; n++) {
				if (gone() || (p.system && !p.system.picked)) break;
				news({ phase: 'downloading', done: Math.round((p.size * n) / steps), total: Math.round(p.size), file: p.file });
				await wait(200);
			}
			if (p.system?.picked) p.system.installed_at = now();
		}
		if (parts.length && !gone()) news({ phase: 'extracting', done: 0, total: 0 }), await wait(1300);
		const e = users()[0];
		if (!e) return;
		const size = files === 'quick-install' ? main.systems.filter((s) => s.picked).reduce((n, s) => n + s.size, 60e6) : (parts[0]?.size ?? e.size);
		for (const u of users()) Object.assign(u, { status: 'ok', progress: null, error: '', version: next, size, checked_at: now() }, parts.length && { installed_at: now() }, u === home && { size: home.download_size }, u.id === 'hwinfo' && { size: images.hwinfo.size });
		this.settle();
		this.together();
		this.send('run', { id: files, name: main.added?.length > 1 ? `${main.name} ${e.name}` : main.name, old, new: next, result: parts.length ? (old ? 'updated' : 'installed') : 'current', error: '' });
	}
	// an ISO of somebody's own: only its name is looked at
	async addISO(file, size, known) {
		const name = known ?? (file.replace(/\.iso$/i, '').replace(/[-_.](x86_64|amd64|x64)\b/gi, '').replace(/[-_]+/g, ' ').trim() || 'ISO'), id = isoID(file, name);
		const i = { file, id, name, size, total: size, state: 'checking', text: '' };
		this.state.isos = [...this.state.isos, i].sort((a, b) => a.name.localeCompare(b.name));
		if (!known) this.state.free -= size, await wait(1800);
		if (!this.state.isos.includes(i)) return;
		const windows = /^(win|windows)[\d _-]/i.test(file), none = /bsd/i.test(file), esxi = /esxi|vmware/i.test(file), cd = /^fd\d|haiku|dos|bios|firmware/i.test(file);
		if (none) Object.assign(i, { state: 'problem', text: "Can't start over the network: this system needs a disk or a USB stick." });
		else {
			const server = /server/i.test(file), eleven = windows && !server && !/10/.test(file);
			if (windows) i.editions = server ? ['Standard', 'Standard (Desktop Experience)', 'Datacenter', 'Datacenter (Desktop Experience)'] : ['Home', 'Education', 'Pro'];
			Object.assign(i, { state: 'ok', text: windows ? `Should start with ${eleven ? 'UEFI and TPM 2.0' : 'BIOS and UEFI'} · needs about 4 GB of RAM` : cd ? 'Starts like a CD with BIOS, may not work' : esxi ? 'Should start with BIOS and UEFI · needs about 8 GB of RAM' : `Should start with BIOS and UEFI · needs about ${Math.ceil(size / 1e9) + 2} GB of RAM` });
			const kind = windows ? { variants: [{ id: `${id}/setup`, label: 'Setup' }, { id: `${id}/unattended`, label: 'Unattended' }], category: 'install', tags: ['windows', server ? 'server' : 'desktop'], arch: eleven ? ['efi'] : ['bios', 'efi'], kernel: false, secure_boot: true, screen: 'graphical' } : cd ? { category: 'tools', tags: [], arch: ['bios'], kernel: false, warning: i.text, secure_boot: false, screen: 'no' } : esxi ? { category: 'install', tags: ['server'], arch: ['bios', 'efi'], kernel: false, secure_boot: false, screen: 'no' } : { category: 'install', tags: ['linux'], arch: ['bios', 'efi'], kernel: true, secure_boot: true, screen: 'yes' };
			const order = ['install', 'rescue', 'security', 'tools'];
			const at = this.state.images.findIndex((e) => order.indexOf(e.category) > order.indexOf(kind.category) || (e.category === kind.category && e.name.localeCompare(name) > 0));
			this.state.images.splice(at < 0 ? this.state.images.length : at, 0, { id, name, files: id, downloads: false, enabled: true, args: '', version: '', size, error: '', own: 'iso', iso: file, installed_at: null, checked_at: null, status: 'ok', progress: null, ...kind });
		}
		this.send('images', null);
	}
	// one by its link: 15 seconds
	async loadISO(file, host) {
		const total = 3.1e9, i = { file, id: `iso-link-${file}`, name: file.replace(/\.iso$/i, ''), size: 0, total, state: 'loading', text: `from ${host}` };
		this.state.isos = [...this.state.isos, i];
		for (let n = 0; n <= 75; n++) {
			await wait(200);
			if (!this.state.isos.includes(i)) return;
			i.size = Math.round((total * n) / 75);
			this.send('progress', { id: i.id, phase: 'downloading', done: i.size, total });
		}
		this.state.isos = this.state.isos.filter((o) => o !== i);
		this.addISO(file, total);
		this.send('images', null);
	}
	iso(file) {
		const i = this.state.isos.find((i) => i.file === file);
		if (!i) throw new Problem(404, `no ISO ${file}`);
		return i;
	}
	settle() {
		const q = this.entry('quick-install');
		if (!q.systems.some((s) => s.picked)) Object.assign(q, { status: 'pick', version: '', size: 0 });
	}
	// e has left the menu, so no machine boots it next time
	takeBack(e) {
		for (const m of this.machines.filter((m) => m.next.split('/')[0] === e.id)) {
			if (m.plan) (m.plan = undefined), (m.stopped = `${e.name} was deleted`);
			m.next = '';
			m.note('MENU', `Next boot taken back: ${e.name} was deleted`);
			m.news();
		}
	}
	turn(e, on) {
		if (e.always && !on) throw new Problem(400, `${e.name} is always on`);
		if (e.iso && !on) throw new Problem(400, `${e.name} is in the menu as long as its ISO is there`);
		if (on === e.enabled) return;
		if (!on) this.takeBack(e);
		if (e.languages && on) return this.speak(e, e.language);
		if (e.languages) for (const l of e.added.slice()) this.takeBack({ id: l.id, name: `${e.name} ${l.name}` }), (e.added = undefined), (e.files = e.id);
		if (on) {
			const same = this.users(e.files)[0];
			Object.assign(e, { enabled: true, status: 'ok', error: '' }, same && { version: same.version, size: same.size, installed_at: same.installed_at, checked_at: same.checked_at });
			if (e.id === 'home-assistant') Object.assign(e, { version: '', size: 0, installed_at: null }); // the file of its own
			if (e.id === 'hwinfo' && same) e.size = images.hwinfo.size; // without the systems
			if (e.downloads && !e.version) this.update([e.files]);
		} else Object.assign(e, { enabled: false, status: 'off', version: '', size: 0, installed_at: null, checked_at: null, progress: null, error: '' });
	}

	// --- splash pictures ---
	async picture(name, kind) {
		const url = this.uploads.get(name) ?? pictures[`../../splash/${name}.png`];
		if (kind !== 'loading') return url;
		// Pixie comes on it while something loads (paint in qr.go)
		const load = (src) => new Promise((done, failed) => Object.assign(new Image(), { onload: (ev) => done(ev.target), onerror: failed, src }));
		const [back, pixie] = await Promise.all([load(url), load(pictures['../../splash/pixie.png'])]);
		const c = Object.assign(document.createElement('canvas'), { width: Math.max(1024, back.width), height: Math.max(768, back.height) }), ctx = c.getContext('2d');
		ctx.fillRect(0, 0, c.width, c.height);
		ctx.drawImage(back, (c.width - back.width) / 2, (c.height - back.height) / 2);
		ctx.drawImage(pixie, c.width - 282, c.height - 92 - pixie.height);
		return URL.createObjectURL(await new Promise((done) => c.toBlob(done)));
	}
}

async function sshKey({ key, name }) {
	const [type, data, ...comment] = key.trim().split(/\s+/);
	let raw = '';
	try {
		raw = atob(data ?? '');
	} catch {} // no base64
	refuse({ key: (!/^(ssh-(ed25519|rsa)|ecdsa-sha2-nistp\d+|sk-[\w@.-]+)$/.test(type) || raw.length < 32) && 'this is not a public key, it starts with ssh-ed25519 or ssh-rsa' });
	const sum = await crypto.subtle.digest('SHA-256', Uint8Array.from(raw, (c) => c.charCodeAt(0)));
	const bytes = new Uint8Array(sum), hex = [...bytes.slice(0, 2)].map((b) => b.toString(16).padStart(2, '0')).join('');
	const called = name || comment.join(' ') || 'key-' + hex;
	return { line: [type, data, called].join(' ').trim(), type, name: called, fingerprint: 'SHA256:' + btoa(String.fromCharCode(...bytes)).replace(/=+$/, '') };
}

// what a token may do (tokenRoutes in tokens.go): the first ones read, the others need one that controls
const reads = ['GET /api/v1/machines', 'GET /api/v1/machines/{mac}', 'GET /api/v1/machines/{mac}/log', 'GET /api/v1/machines/{mac}/logs/{log}', 'GET /api/v1/images', 'GET /api/v1/events'];
const controls = ['PUT /api/v1/machines/{mac}', 'POST /api/v1/machines/{mac}/now', 'POST /api/v1/machines/{mac}/restart', 'POST /api/v1/machines/{mac}/wake', 'POST /api/v1/images/{id}/update', 'POST /api/v1/images/update'];
function admit(s, token, route) {
	const t = s.tokens.find((t) => t.token === token && !(Date.parse(t.expires_at) <= Date.now()));
	if (!t) throw new Problem(401, 'the token is wrong, deleted or expired');
	if (![...reads, ...controls].includes(route)) throw new Problem(403, 'no such API endpoint, or it is closed to tokens');
	if (!reads.includes(route) && t.kind !== 'control') throw new Problem(403, 'this token may only read, use one that may control');
	t.last_used = now();
}

function saveScript(s, d, body, id) {
	const i = d.scripts.findIndex((o) => o.id === id), old = d.scripts[i] ?? { id: crypto.randomUUID?.() ?? String(Math.random()), always: true };
	if (id && i < 0) refuse({ name: 'this script was deleted meanwhile' });
	const script = { ...old, ...body, id: old.id }, first = script.type === 'cloud-init' ? '#cloud-config' : '#!';
	script.name = (script.name ?? '').trim();
	if ('text' in body)
		refuse({
			name: !script.name ? 'enter a name' : d.scripts.some((o) => o.id !== script.id && o.name === script.name) && 'another script has this name',
			text: !script.text.startsWith(first) && `the first line starts with ${first}`
		});
	i < 0 ? d.scripts.push(script) : (d.scripts[i] = script);
}

// as checkWindows in wininstall.go
const badWinUser = (u) => (!/^[\w-]([\w. -]{0,18}[\w-])?$/.test(u) ? 'the user takes up to 20 letters, digits, spaces, _ and -' : /^(administrator|guest|defaultaccount|wdagutilityaccount|system|none)$/i.test(u) && 'Windows uses this name itself, take another one');
const badWinHost = (h) => (!/^[a-z0-9]([a-z0-9-]{0,13}[a-z0-9])?$/i.test(h) || /^\d+$/.test(h)) && 'the name of the machine takes up to 15 letters, digits and -, and not only digits';
function checkWindows(a, o) {
	if (a.image.startsWith('file:')) {
		const gone = o.defaults.answer_files.find((f) => a.image === `file:${f.id}`)?.disks.find((n) => !o.disks.some((d) => d.name === n));
		return refuse({ image: gone && `this answer file is for ${gone}, which the machine does not have` });
	}
	const { server } = o.windows, kinds = [/[A-Z]/, /[a-z]/, /\d/, /[^A-Za-z\d]/].filter((k) => k.test(a.password)).length;
	refuse({
		image: !o.systems.some((s) => s.id === a.image) && 'pick a system',
		disk: !o.disks.some((d) => d.name === a.disk) && 'pick a disk',
		hostname: badWinHost(a.hostname),
		user: !server && (badWinUser(a.user) || (a.user.toLowerCase() === a.hostname.toLowerCase() && 'the machine has this name, take another one')),
		password: !a.password ? 'enter a password' : badPassword(a.password) || (server && kinds < 3 && 'Windows Server wants three of these in it: capital letters, small letters, digits, signs'),
		timezone: !a.timezone && 'pick a time zone',
		keymap: !a.keymap && 'pick a keyboard layout'
	});
}

function checkAnswers(a, o) {
	if (o.windows) return checkWindows(a, o);
	const [address, bits] = a.address.split('/');
	refuse({
		image: !o.systems.some((s) => s.id === a.image) && 'pick a system',
		disk: !o.disks.some((d) => d.name === a.disk) && 'pick a disk',
		hostname: !HOST.test(a.hostname) && 'the name of the machine takes only letters, digits and -',
		user: badUser(a.user),
		password: !a.password && !o.defaults.saved ? 'enter a password' : badPassword(a.password),
		address: a.address && !(ip4(address) && bits > 0 && bits < 33) && 'enter an address with its network, like 192.0.2.50/24',
		gateway: a.gateway && !ip4(a.gateway) && 'this is not an address',
		dns: a.dns && !a.dns.split(/[ ,]+/).every(ip4) && 'this is not an address',
		timezone: !a.timezone && 'pick a time zone',
		keymap: !a.keymap && 'pick a keyboard layout'
	});
}

// the files for the UEFI Shell and for FreeDOS
const toolAnswers = (id) => ({
	list: (s) => s.toolFiles[id],
	clear: (s) => {
		s.state.free += s.toolFiles[id].reduce((n, f) => n + f.size, 0);
		s.toolFiles[id] = [];
		s.send('images', null);
	},
	add: (s, { file }, { size }) => {
		if (s.toolFiles[id].some((f) => f.name.toLowerCase() === file.toLowerCase())) throw new Problem(409, `${file} is there already: delete it first`);
		s.toolFiles[id] = [...s.toolFiles[id], { name: file, size, problem: '', folder: false }].sort((a, b) => (a.name < b.name ? -1 : 1));
		s.state.free -= size;
		s.send('images', null);
	},
	remove: (s, { file }) => {
		s.state.free += s.toolFiles[id].find((f) => f.name === file)?.size ?? 0;
		s.toolFiles[id] = s.toolFiles[id].filter((f) => f.name !== file);
		s.send('images', null);
	},
	look: (s, { file }) => {
		const { size } = s.toolFiles[id].find((f) => f.name === file), name = file.replace(/\.(zip|tar|tar\.gz|tgz)$/i, '.CAP');
		if (s.toolFiles[id].some((f) => f.name.toLowerCase() === name.toLowerCase())) throw new Problem(400, `Already there, delete first: ${name}`);
		return { files: [{ name, from: name, size }], left: [] };
	},
	unpack: (s, { file }) => {
		const { name, size } = toolAnswers(id).look(s, { file }).files[0];
		s.toolFiles[id] = [...s.toolFiles[id], { name, size, problem: '', folder: false }].sort((a, b) => (a.name < b.name ? -1 : 1));
		s.state.free -= size;
		s.send('images', null);
	}
});

const shell = toolAnswers('uefi-shell'), dos = toolAnswers('freedos');

// Every route of the server, which TestDemoRoutes compares. s: the server, p: the parts in {}, body: the JSON of the request
const routes = {
	'GET /api/uefi-shell': shell.list,
	'DELETE /api/uefi-shell': shell.clear,
	'POST /api/uefi-shell/{file}': shell.add,
	'DELETE /api/uefi-shell/{file}': shell.remove,
	'GET /api/uefi-shell/{file}/unpack': shell.look,
	'POST /api/uefi-shell/{file}/unpack': shell.unpack,
	'GET /api/freedos': dos.list,
	'DELETE /api/freedos': dos.clear,
	'POST /api/freedos/{file}': dos.add,
	'DELETE /api/freedos/{file}': dos.remove,
	'GET /api/freedos/{file}/unpack': dos.look,
	'POST /api/freedos/{file}/unpack': dos.unpack,
	'GET /api/auth': (s) => ({ setup: false, authenticated: s.loggedIn }),
	'POST /api/setup': (s) => void (s.loggedIn = true),
	'POST /api/login': (s) => void (s.loggedIn = true),
	'POST /api/logout': (s) => void (s.loggedIn = false),
	'PUT /api/password': (s, p, { password }) => {
		if (password.length < 8) throw new Problem(400, 'the password needs at least 8 characters');
	},
	'GET /api/tokens': (s) => s.tokens.map(({ token, ...t }) => t).sort((a, b) => a.name.localeCompare(b.name)),
	'POST /api/tokens': (s, p, { name, kind, expires_at }) => {
		refuse({ name: !name?.trim() && 'enter a name', kind: !['read', 'control'].includes(kind) && 'the kind is read or control', expires_at: expires_at && Date.parse(expires_at) <= Date.now() && 'this time is over already' });
		const secret = btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(24)))).replaceAll('+', '-').replaceAll('/', '_');
		const t = { id: Math.max(0, ...s.tokens.map((o) => o.id)) + 1, name: name.trim(), kind, created_at: now(), expires_at: expires_at ?? null, last_used: null, token: 'pc_demo_' + secret };
		s.tokens.push(t);
		return t;
	},
	'DELETE /api/tokens/{id}': (s, { id }) => {
		if (!s.tokens.some((t) => t.id === +id)) throw new Problem(404, 'no such token');
		s.tokens = s.tokens.filter((t) => t.id !== +id);
	},
	'GET /api/state': ({ newer, asked, state: { images, isos, plugins, ...rest } }) => ({ ...rest, upgrade: rest.settings.look_for_releases || asked ? newer : null }),
	'GET /api/v1/images': (s) => {
		const { images, isos, plugins } = s.state;
		const there = (e) => !e.enabled && e.id !== 'home-assistant' && s.users(e.files).some((u) => u.version); // nothing to download
		return { images: images.map((e) => (there(e) ? { ...e, download_size: 0 } : e)), isos, plugins };
	},
	'GET /api/v1/events': () => 'event: ping\ndata: {}\n\n', // the web UI has a stream, see main.js
	'PUT /api/entries/{id}': (s, { id }, body) => {
		const e = s.entry(id);
		if ('args' in body) e.args = body.args.trim().split(/\s+/).join(' ');
		for (const y of e.systems ?? []) {
			const on = body.picked ? body.picked.includes(y.id) : y.id === body.add || (y.picked && y.id !== body.remove);
			if (!on) Object.assign(y, { picked: false, installed_at: null });
			else if (!y.picked) (y.picked = true), s.update([e.files]);
		}
		if (e.systems) s.settle();
		if (body.language) s.speak(e, body.language);
		if (body.remove_language) {
			if (e.added.length === 1) throw new Problem(409, `${e.name} is in no other language: delete the image`);
			const l = e.added.find((l) => l.language === body.remove_language);
			e.added = e.added.filter((o) => o !== l);
			s.takeBack({ id: l.id, name: `${e.name} ${l.name}` });
			s.together();
		}
		if ('enabled' in body) s.turn(e, body.enabled);
		s.send('images', null);
	},
	'POST /api/v1/images/{id}/update': (s, { id }) => s.update(s.entry(id).id === id ? s.filesOf(s.entry(id)) : [id]),
	'POST /api/v1/images/update': (s) => s.update(s.state.images.filter((e) => e.enabled && e.downloads && e.status !== 'pick').flatMap(s.filesOf)),
	'GET /api/v1/machines': (s) => s.machines.map((m) => m.json()).sort((a, b) => b.last_seen.localeCompare(a.last_seen)),
	'GET /api/v1/machines/{mac}': (s, { mac }) => {
		const { boots, installed, hardware, hwtests } = s.machine(mac);
		return structuredClone({ boots, installed, hardware, hwtests });
	},
	'GET /api/clients/find': (s) => found(s, devices),
	'POST /api/clients/find': async (s) => {
		await wait(1500);
		return found(s, devices);
	},
	'POST /api/clients': (s, p, { mac, name = '' }) => {
		const digits = mac.toLowerCase().replace(/[:.\-\s]/g, ''), key = digits.match(/../g)?.join(':');
		const old = s.machines.find((m) => m.mac === key);
		refuse({ mac: !/^[0-9a-f][02468ace][0-9a-f]{10}$/.test(digits) ? 'enter the MAC of a network card, like 52:54:00:12:34:56' : old && `${old.name || old.hostname || old.model || key} is in the list already` });
		const m = new Machine(s, { hostname: '', ip: '', ...devices.find((d) => d.mac === key), mac: key, added: true, arch: '', known: 0 });
		if (devices.some((d) => d.mac === key)) m.answered = now();
		m.name = name.trim().slice(0, 64);
		s.machines.push(m);
		m.news();
	},
	'DELETE /api/clients/{mac}': (s, { mac }) => {
		const m = s.machine(mac);
		if (['started', 'loading', 'writing', 'finishing'].includes(m.install?.state)) throw new Problem(409, 'an installation runs on this machine, delete it after that');
		m.begin(); // ends what is under way
		s.machines = s.machines.filter((o) => o !== m);
		m.see(null);
	},
	'GET /api/v1/machines/{mac}/log': (s, { mac }) => s.machine(mac).log,
	'GET /api/v1/machines/{mac}/logs/{log}': (s, { mac, log }) => {
		if (!s.machine(mac).logs[log]) throw new Problem(404, 'this log is deleted');
		return s.machine(mac).logs[log];
	},
	'GET /api/log': () => serverLog(),
	'DELETE /api/logs': (s) => {
		for (const m of s.machines) {
			m.log = [];
			m.logs = {};
			for (const b of m.boots) delete b.log;
		}
		s.state.logs = 0;
	},
	'GET /api/clients/{mac}/messages': (s, { mac }) => messages(s.machine(mac)),
	'PUT /api/v1/machines/{mac}': (s, { mac }, { next, name, notes }) => {
		const m = s.machine(mac), t = next ? s.target(next, m.arch) : null;
		if (t?.problem) throw new Problem(400, `${t.label} ${t.problem}, so it can't be the next boot`);
		if (next !== undefined) (m.next = next), (m.plan = undefined), (m.stopped = '');
		if (next !== undefined && m.install?.state === 'auto') (m.install.state = 'waiting'), m.show();
		if (name !== undefined) m.name = name.trim().slice(0, 64);
		if (notes !== undefined) m.notes = notes.trim().slice(0, 1000);
		m.news();
	},
	'GET /api/clients/{mac}/screen': () => null, // see Socket
	'POST /api/clients/{mac}/keys': (s, { mac }, { keys, tty }) => {
		const m = s.machine(mac);
		if (!m.view) throw new Problem(404, 'the machine is not in the boot menu');
		m.view.key(keys, tty);
	},
	'POST /api/clients/{mac}/start': (s, { mac }, { system }) => s.machine(mac).start(system),
	'GET /api/clients/{mac}/shell': () => null,
	'GET /api/clients/{mac}/file': () => null, // see Socket
	'POST /api/v1/machines/{mac}/now': async (s, { mac }) => {
		const m = s.machine(mac), t = s.target(m.next, m.arch);
		if (!m.view?.menu) throw new Problem(409, 'Linux runs there now, reload the page');
		await wait(300);
		m.next = '';
		m.note('MENU', `Next boot: ${t.label}`);
		m.load(t, true);
	},
	'POST /api/v1/machines/{mac}/restart': (s, { mac }) => s.machine(mac).restart(true),
	'POST /api/v1/machines/{mac}/wake': (s, { mac }) => {
		if (s.machine(mac).view) throw new Problem(409, 'the machine is on');
		s.machine(mac).wakeUp();
	},
	'GET /api/install/plans': (s) => ({
		systems: s.planSystems(), last: s.installedLast ?? '', zones: Intl.supportedValuesOf('timeZone'), defaults: s.defaults,
		machines: Object.fromEntries(s.machines.map((m) => [m.mac, { at: m.known ? new Date(m.known).toISOString() : null, disks: m.pickable() }]))
	}),
	'POST /api/install/plans': (s, p, { confirm, next, image, machines, user, timezone, keymap, scripts }) => {
		const y = s.planSystems().find((y) => y.next === next && y.image === image), names = machines.map((m) => m.hostname.toLowerCase()), errors = {};
		if (!y || y.bad) throw new Problem(422, y ? `this answer file can't be used here: ${y.bad}` : 'pick a system and a machine');
		const { windows } = y, own = !!y.disk;
		for (const [i, { mac, hostname, disk }] of machines.entries()) {
			const m = s.machine(mac), t = s.target(next, m.arch);
			errors[`machine ${mac}`] = t.problem ? `${t.entry?.name ?? next} ${t.problem}` : m.install && !['done', 'failed'].includes(m.install.state) && 'an installation runs there';
			errors[`hostname ${mac}`] = !own && ((windows ? badWinHost(hostname) : !HOST.test(hostname) && 'the name of the machine takes only letters, digits and -') || (names.indexOf(hostname.toLowerCase()) < i && 'another machine gets this name'));
			errors[`disk ${mac}`] = !m.known ? 'its disks are not known yet: start the Hardware scan there once' : !disk && 'pick a disk';
		}
		refuse({ user: !own && !windows?.server && (windows ? badWinUser(user) : badUser(user)), ...errors });
		if (!confirm) return;
		for (const { mac, hostname, disk } of machines) {
			const m = s.machine(mac), at = m.pickable().findIndex((d) => d.key === disk), d = m.planDisks(!!windows)[at];
			m.next = next;
			m.stopped = '';
			m.plan = { own: s.defaults.answer_files?.find((f) => image === `file:${f.id}`), system: y.name, hostname, disk: m.pickable()[at].text, until: new Date(Date.now() + s.state.settings.zero_touch_hours * 3600_000).toISOString(), answers: { image, disk: d.name, hostname, user, timezone, keymap, scripts, keys: '', address: '' } };
			m.note('MENU', `May install ${y.name} without questions at its next boot`);
		}
	},
	'GET /api/install/{mac}': (s, { mac }, body, query) => {
		const i = s.machine(mac).install, a = i?.answers;
		if (!i || i.state === 'starting') return { id: '', state: 'none', percent: 0, text: '', hostname: '', address: '' };
		return { id: i.id, state: i.state, percent: i.percent, text: '', planned: i.planned, hostname: a?.hostname ?? '', address: a?.address ?? '', ...(i.state === 'done' && i.offer.password && { user: a.user, password: i.offer.password }), ...(query.has('offer') && { offer: i.offer }) };
	},
	'PUT /api/install/{mac}': (s, { mac }, { id, confirm, ...answers }) => {
		const m = s.machine(mac), i = m.install;
		if (!i) throw new Problem(404, 'the installer does not wait on this machine any more');
		if (i.state !== 'waiting') throw new Problem(409, 'this installation has started already');
		checkAnswers(answers, i.offer);
		if (confirm) m.doInstall(answers);
	},
	'GET /api/install/defaults': (s) => s.defaults,
	'PUT /api/install/defaults': (s, p, { user, password, forget, keymap, timezone }) => {
		refuse({ user: user && badUser(user), password: badPassword(password) });
		Object.assign(s.defaults, { user, keymap, timezone, saved: !!password || (s.defaults.saved && !forget) });
	},
	'POST /api/install/keys': async (s, p, body) => {
		const k = await sshKey(body), d = s.defaults;
		if (body.check) return k;
		refuse({ key: d.key_list.some((o) => o.fingerprint === k.fingerprint) && 'this key is in the list already' });
		d.key_list.push(k);
	},
	'DELETE /api/install/keys/{fingerprint}': (s, { fingerprint }) => void (s.defaults.key_list = s.defaults.key_list.filter((k) => k.fingerprint !== fingerprint)),
	'POST /api/install/scripts': (s, p, body) => saveScript(s, s.defaults, body),
	'PUT /api/install/scripts/{id}': (s, { id }, body) => saveScript(s, s.defaults, body, id),
	'DELETE /api/install/scripts/{id}': (s, { id }) => void (s.defaults.scripts = s.defaults.scripts.filter((o) => o.id !== id)),
	'PUT /api/install/windows-defaults': (s, p, { user, keymap, timezone }) => {
		refuse({ user: user && badWinUser(user) });
		s.defaults.windows = { user, keymap, timezone };
	},
	'POST /api/install/answer-files': (s, p, { name = '', text = '' }) => {
		refuse({ name: !name.trim() && 'enter a name of up to 60 characters', text: !text.includes('<unattend') && 'this is no answer file: it has to begin with <unattend>' });
		(s.defaults.answer_files ??= []).push({ id: String(Math.random()), name: name.trim(), disks: [...new Set([...text.matchAll(/<DiskID>(\d+)</g)].map((m) => `Disk ${m[1]}`))] });
	},
	'DELETE /api/install/answer-files/{id}': (s, { id }) => void (s.defaults.answer_files = s.defaults.answer_files.filter((f) => f.id !== id)),
	'PUT /api/settings': (s, p, body) => {
		const web = (body.web_address ?? '').trim();
		refuse({ web_address: web && !/^(https?:\/\/)?[\w.-]+(:\d+)?\/?$/.test(web) && 'enter an address like https://pxe.example.org' });
		Object.assign(s.state.settings, body, { web_address: web });
		if (!s.state.settings.zero_touch)
			for (const m of s.machines) {
				if (m.plan) m.next = '';
				if (m.install?.state === 'auto') (m.install.state = 'waiting'), m.show();
				(m.plan = undefined), (m.stopped = ''), m.news();
			}
		const name = body.interface || 'eth0';
		s.state.server.net = { interface: name, ip: name === 'eth0' ? '192.0.2.2' : '198.51.100.2', source: body.interface ? 'setting' : 'route' };
		s.send('images', null);
	},
	'POST /api/upgrade/look': (s) => {
		s.asked = true;
	},
	'POST /api/upgrade': (s) => {
		if (!s.newer || s.newer.busy) throw new Problem(409, s.newer ? 'the upgrade runs already' : 'there is no newer release');
		s.newer = { ...s.newer, busy: true };
		const total = 31.4e6;
		for (let n = 0; n <= 20; n++) setTimeout(() => s.send('progress', { id: 'pxechamp', phase: 'downloading', done: Math.round((total * n) / 20), total }), n * 200);
		setTimeout(() => {
			s.state.build.version = s.newer.version;
			s.newer = null;
			s.send('images', null);
		}, 5000);
	},
	'POST /api/splash': async (s, p, file) => {
		const url = URL.createObjectURL(file), image = await createImageBitmap(file).catch(() => null);
		if (!image || file.type !== 'image/png') throw new Problem(400, 'this is not a PNG');
		s.uploads.set(file.name, url);
		s.state.splash = [...s.state.splash.filter((o) => o.name !== file.name), { name: file.name, size: file.size, width: image.width, height: image.height, built_in: false, on: true }];
		return { name: file.name };
	},
	// the page sends no file, see main.js
	'POST /api/isos/{file}': (s, { file }, { size }) => {
		if (s.state.isos.some((i) => i.file === file)) throw new Problem(409, `${file} is there already: delete it first`);
		s.addISO(file, size);
	},
	'POST /api/isos': async (s, p, { url }) => {
		const link = URL.parse(url.trim());
		if (!/^https?:$/.test(link?.protocol)) throw new Problem(400, 'This is no link. It starts with https:// or http://');
		await wait(700);
		const file = decodeURIComponent(link.pathname.split('/').pop());
		if (!/\.iso$/i.test(file)) throw new Problem(400, 'This is a web page, not an ISO. Copy the link of the download itself.');
		if (s.state.isos.some((i) => i.file === file)) throw new Problem(400, `${file} is there already: delete it first`);
		s.loadISO(file, link.host);
		return { file };
	},
	'PUT /api/isos/{file}': (s, { file }, { name }) => {
		const i = s.iso(file), e = s.entry(i.id);
		if (!e) throw new Problem(400, 'only an ISO in the boot menu has a name');
		if (name.trim() && !/^[\p{L}\d .,()+-]{1,60}$/u.test(name.trim())) throw new Problem(400, 'a name has letters, digits, spaces and .,()+- and at most 60 characters');
		e.name = name.trim() || i.name;
		s.send('images', null);
	},
	'DELETE /api/isos/{file}': (s, { file }) => {
		const i = s.iso(file), e = s.entry(i.id);
		if (e) s.takeBack(e);
		s.state.isos = s.state.isos.filter((o) => o !== i);
		s.state.images = s.state.images.filter((e) => e.id !== i.id);
		if (i.state !== 'loading') s.state.free += i.size;
		s.send('images', null);
	},
	'GET /api/drivers': (s) => s.driverPacks,
	// nothing looks into the file here
	'POST /api/drivers/{name}': (s, { name }, body) => {
		const archive = !(body instanceof FormData);
		s.driverPacks = [{ name, size: body.size, loads: 0, own: false, archive, found: archive ? 1 : 0, problem: '', drivers: archive ? [] : [{ file: name + '.inf', name, devices: 1, class: 'Net', provider: '', version: '', date: '', windows: '', problem: '' }] }, ...s.driverPacks];
		s.state.free -= body.size;
		s.send('images', null);
	},
	'POST /api/drivers/{name}/unpack': (s, { name }) => {
		const p = s.driverPacks.find((p) => p.name === name), folder = name.replace(/\.\w+$/, '');
		Object.assign(p, { name: folder, archive: false, found: 0, drivers: [{ file: folder + '.inf', name: folder, devices: 1, class: 'Net', provider: '', version: '', date: '', windows: '', problem: '' }] });
		s.send('images', null);
	},
	'DELETE /api/drivers/{name}': (s, { name }) => {
		s.state.free += s.driverPacks.find((p) => p.name === name)?.size ?? 0;
		s.driverPacks = s.driverPacks.filter((p) => p.name !== name);
		s.send('images', null);
	},
	'GET /api/themes/{name}': () => {
		throw new Problem(404, 'no such theme'); // the demo has no files
	},
	'GET /api/splash/{name}': (s, { name }, body, query) => s.picture(name, query.keys().next().value),
	'PUT /api/splash/{name}': (s, { name }, { on }) => {
		if (!on && s.state.splash.filter((o) => o.on).length === 1) throw new Problem(400, 'one picture has to stay on');
		s.state.splash.find((o) => o.name === name).on = on;
	},
	'DELETE /api/splash/{name}': (s, { name }) => {
		s.state.splash = s.state.splash.filter((o) => o.name !== name);
		if (!s.state.splash.some((o) => o.on)) s.state.splash[0].on = true;
	}
};

const patterns = Object.entries(routes).map(([route, answer]) => {
	const [method, path] = route.split(' ');
	return { route, method, answer, fixed: !path.includes('{'), path: new RegExp('^' + path.replace(/\{(\w+)\}/g, '(?<$1>[^/]+)') + '$') };
}).sort((a, b) => b.fixed - a.fixed);

export const server = new Server();

// what the server says to a request; it throws a Problem
export async function answer(method, url, body, token) {
	const u = new URL(url, 'http://demo');
	for (const r of patterns) {
		const m = r.method === method && u.pathname.match(r.path);
		if (!m) continue;
		if (token) admit(server, token, r.route);
		return r.answer(server, Object.fromEntries(Object.entries(m.groups ?? {}).map(([k, v]) => [k, decodeURIComponent(v)])), body, u.searchParams);
	}
	throw new Problem(404, `the demo has no ${method} ${u.pathname}`);
}
