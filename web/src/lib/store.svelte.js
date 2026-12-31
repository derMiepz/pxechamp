// Data shared by the pages: GET /api/state and /api/v1/images, kept current by the server-sent events of /api/v1/events.
import { toast } from 'svelte-sonner';
import { goto } from '$app/navigation';
import { page } from '$app/state';
import { api, auth } from '#lib/api.js';
import { installName } from '#lib/format.js';
import { measure } from '#lib/speed.svelte.js';
import { arrived } from '#lib/upgrade.js';

export const data = $state({
	// GET /auth: { setup, authenticated }, null = not checked yet. The layout shows the setup or
	// login card while one is needed.
	auth: null,
	about: null, // server, free, total, logs (bytes), build (from /state)
	clients: [], // the machines, from /v1/machines
	entries: [], // the entries with their state, status and progress
	isos: [], // the files in DATA/custom/isos: file, id (of the entry), name, size, total, state (loading, failed, copying, checking, ok, problem), text, same
	settings: null, // update_time, menu_timeout, interface, windows_port, secure_boot, keep_logs, automatic_scan, scan_every, zero_touch, zero_touch_hours
	upgrade: null, // a newer release of PXEChamp: version, url, by, command, busy, error
	secureBootKey: '', // the fingerprint of our key, '' = Secure Boot is off
	splash: [], // the splash pictures
	themes: [], // the CSS files in DATA/custom/themes: name, version
	plugins: [], // the images of your own that have a fault: id, problem
	loaded: false,
	adding: null // the image whose dialog asks for its language, before it is added
});

export const needsSetup = () => !!data.auth?.setup;
export const needsLogin = () => !!data.auth && !data.auth.setup && !data.auth.authenticated;

// any 401 means the session is gone: back to the login
auth.onUnauthorized = () => {
	if (data.auth) data.auth.authenticated = false;
	installing.clear();
	stop();
};

const picks = new Map(); // MAC: { wish: { next }, saved }, the next boots picked here that no reload has brought yet
let asks = 0; // reloads of the clients so far
let shown = 0; // the one that is shown: an answer that comes after a newer one is dropped

// the MACs of the machines that were seen here while Quick install ran: only their end is news
const installing = new Set();
function tellInstalled(c) {
	const { mac, name, install } = c;
	if (['auto', 'keyboard', 'answered', 'started', 'loading', 'writing', 'finishing'].includes(install?.state)) return installing.add(mac);
	const path = `/clients/${mac}`;
	if (!installing.delete(mac) || page.url.pathname === path) return; // its own page shows the end
	const action = { label: 'Open', onClick: () => goto(`${path}?tab=install`) };
	if (install?.state === 'done') toast.success(`${name || install.hostname} is installed`, { description: install.system, action });
	else if (install?.state === 'failed')
		toast.error(`${name || install.hostname}: ${installName(c)} failed`, { description: install.text?.split('\n')[0], action, duration: Infinity, closeButton: true });
}

async function loadClients() {
	const ask = ++asks;
	const saved = [...picks.values()].filter((p) => p.saved); // this answer has them
	const clients = await api.get('/v1/machines');
	if (ask < shown) return;
	shown = ask;
	for (const [mac, p] of picks) if (saved.includes(p)) picks.delete(mac);
	for (const c of clients) if (picks.has(c.mac)) Object.assign(c, picks.get(c.mac).wish);
	data.clients = clients;
	clients.forEach(tellInstalled);
}

// sets the next boot of a machine ({ id, label, variant }, null = the menu): shown
// at once, taken back when it fails
export async function setNextBoot(mac, next) {
	const client = () => data.clients.find((c) => c.mac === mac) ?? {};
	const old = { next: client().next };
	const pick = { wish: { next }, saved: false };
	picks.set(mac, pick);
	Object.assign(client(), pick.wish);
	try {
		await api.put(`/v1/machines/${mac}`, { next: next?.id ?? '' });
		pick.saved = true;
	} catch (e) {
		if (picks.get(mac) === pick) {
			picks.delete(mac);
			Object.assign(client(), old);
		}
		throw e;
	}
}

export async function load() {
	if (!data.auth?.authenticated) data.auth = await api.get('/auth');
	if (!data.auth.authenticated) return stop();
	const [s, i] = await Promise.all([api.get('/state'), api.get('/v1/images'), loadClients()]);
	data.about = { server: s.server, free: s.free, total: s.total, logs: s.logs, build: s.build };
	data.entries = i.images;
	data.isos = i.isos;
	data.settings = s.settings;
	data.upgrade = s.upgrade;
	data.secureBootKey = s.secure_boot_key;
	data.splash = s.splash;
	data.themes = s.themes;
	data.plugins = i.plugins;
	data.loaded = true;
	arrived(s.build.version);
	listen();
}

// run an action, toast success (a text or a component, with the toast's options) or the error,
// then always reload the data; tells whether it worked
export async function run(action, success, options) {
	let ok = false;
	try {
		await action();
		ok = true;
		if (success) toast.success(success, options);
	} catch (e) {
		if (e.status !== 401) toast.error(e.message); // 401: the login shows instead
	}
	await load().catch((e) => e.status !== 401 && toast.error(e.message));
	return ok;
}

// the files (see entry.files) whose "Update now" was clicked here: only they tell when there is nothing new
export const asked = new Set();
export async function updateNow({ id, files, added }) {
	const all = added?.map((l) => l.id) ?? [files];
	for (const f of all) asked.add(f);
	if (!(await run(() => api.post(`/v1/images/${id}/update`)))) for (const f of all) asked.delete(f);
}

// --- server-sent events: progress (per entry), images (they or the settings changed), run (an update ended),
// machine (it did something), ping (every 10 s) ---
let events = null;
let restarting = null;
let reloading = null;
let reloadingClients = null;

// a burst of images events (Update all) is one reload
function reload() {
	reloading ??= setTimeout(() => {
		reloading = null;
		load().catch(() => {});
	}, 250);
}

// a boot is several events within a second
export function reloadClients() {
	reloadingClients ??= setTimeout(() => {
		reloadingClients = null;
		loadClients().catch(() => {});
	}, 250);
}

function stop() {
	clearTimeout(restarting);
	events?.close();
	events = null;
	asked.clear(); // their results may have been missed
}

// a new stream and the state in ms, again and again until it works. Every event puts it off: a
// proxy or a laptop that slept can leave a dead stream open, without any error
function restart(ms = 25000) {
	clearTimeout(restarting);
	if (document.hidden) return;
	restarting = setTimeout(() => {
		stop();
		restart(); // in case load gets no answer at all
		load().catch(() => data.auth?.authenticated && restart(2000));
	}, ms);
}

// A browser has six connections to a server, for all its tabs together, and a stream takes one. So only a tab
// that somebody looks at has a stream, and none that the browser keeps for "back"
globalThis.document?.addEventListener('visibilitychange', () => (document.hidden ? stop() : restart(0)));
globalThis.addEventListener?.('pagehide', stop);
globalThis.addEventListener?.('pageshow', (ev) => ev.persisted && restart(0));

function listen() {
	if (events || document.hidden) return;
	events = new EventSource('/api/v1/events');
	restart();
	for (const kind of ['open', 'ping', 'progress', 'images', 'machine', 'run']) events.addEventListener(kind, () => restart());
	events.addEventListener('progress', (ev) => {
		const p = JSON.parse(ev.data);
		measure(p.id, p.done, `${p.phase} ${p.file ?? ''}`);
		if (p.id === 'pxechamp' && data.upgrade) data.upgrade.progress = p; // its own upgrade
		for (const e of data.entries.flatMap((e) => [e, ...(e.added ?? []).map((l) => Object.assign(l, { enabled: true, files: l.id }))])) if (e.enabled && e.files === p.id) Object.assign(e, { status: 'updating', progress: p });
		for (const i of data.isos) if (i.state === 'loading' && i.id === p.id) Object.assign(i, { size: p.done, total: p.total });
	});
	events.addEventListener('images', reload);
	events.addEventListener('machine', reloadClients);
	events.addEventListener('run', (ev) => {
		const r = JSON.parse(ev.data);
		const here = asked.delete(r.id);
		if (r.result === 'installed' || r.result === 'updated') toast.success(`${r.name} ${r.new} downloaded`);
		else if (r.result === 'current' && here) toast.success(`${r.name} ${r.new} is up to date`);
		// turned off while it was downloading: no failure
		else if (r.result === 'failed' && !r.error.startsWith('stopped: ')) toast.error(`${r.name}: update failed`, { description: r.error });
		reload();
	});
	// the server restarted or the network was gone: EventSource reconnects by itself, the state
	// may have changed meanwhile
	events.addEventListener('open', reload);
	// an error answer (a proxy without its server) ends the EventSource for good: start a new one
	events.addEventListener('error', () => {
		if (events?.readyState === EventSource.CLOSED) restart(2000);
	});
}

// puts an image into the boot menu, or one more language of a Windows; at once here, the reload brings the rest. One with a choice asks first (AddWindows.svelte)
export function addImage(e, answers) {
	const what = e.enabled ? 'Language' : e.name;
	if (!answers && e.languages) return void (data.adding = e);
	Object.assign(e, { enabled: true, status: e.downloads ? 'queued' : 'ok' });
	run(() => api.put(`/entries/${e.id}`, { enabled: true, ...answers }), `${what} added`);
}
