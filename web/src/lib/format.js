// Small display helpers shared by the pages. Times from the API are RFC 3339 strings.
import { region } from '#lib/prefs.svelte.js';

const pad = (n) => String(n).padStart(2, '0');

// a Date as a day in the chosen region's format (prefs), local time
export function formatDay(d) {
	const r = region();
	if (!r) return d.toLocaleDateString(); // auto: the browser's way
	if (!r.locale) return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; // iso
	return d.toLocaleDateString(r.locale, { year: 'numeric', month: '2-digit', day: '2-digit' });
}

// a Date's time of day: 24 h, except the US (and auto where the browser says so); second:
// '2-digit' adds the seconds
export function formatTime(d, second) {
	const r = region();
	if (!r) return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second });
	if (!r.locale) return `${pad(d.getHours())}:${pad(d.getMinutes())}${second ? ':' + pad(d.getSeconds()) : ''}`; // iso
	return d.toLocaleTimeString(r.locale, { hour: r.hour, minute: '2-digit', second });
}

// bytes in IEC units: 512 B, 3.4 GiB
export function bytes(n) {
	const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
	let i = 0;
	for (; n >= 1024 && i < units.length - 1; i++) n /= 1024;
	return `${i ? n.toFixed(1) : n} ${units[i]}`;
}

export const date = (t) => (t ? formatDay(new Date(t)) : '–');
// day plus time (tooltips)
export const dateTime = (t) => (t ? `${formatDay(new Date(t))}, ${formatTime(new Date(t))}` : '–');

// "just now", "5 min ago", "2 h ago", "3 days ago"; nowMs is passed in so callers can tick it
export function ago(t, nowMs = Date.now()) {
	const min = Math.floor((nowMs - Date.parse(t)) / 60_000);
	if (min < 1) return 'just now';
	if (min < 60) return `${min} min ago`;
	const h = Math.floor(min / 60);
	if (h < 24) return `${h} h ago`;
	const days = Math.floor(h / 24);
	return `${days} ${days === 1 ? 'day' : 'days'} ago`;
}

// the search for an image: every word is in its name, its category or its tags
export function matches(search, name, category, tags = []) {
	const text = [name, category, ...tags].join(' ').toLowerCase();
	return search.toLowerCase().split(/\s+/).every((word) => text.includes(word));
}

// why the next boot of a machine would not start now, '' = it would
export const nextProblem = ({ next }) => (next?.problem ? `${next.label}${next.variant ? ' · ' + next.variant : ''} ${next.problem}` : '');
// what a client is called: the name somebody gave it, else its hostname, else its model
export const clientName = (c) => c.name || c.hostname || c.model || 'Unknown';

// What the list of machines is sorted by; '' or 0 = has none, that comes last both ways. A machine that was added and never
// booted counts from then, as its row says, and one that is in the boot menu now comes before all others.
const byText = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' }).compare; // pc-9 before pc-10
const sorts = {
	name: (c) => c.name || c.hostname || c.model,
	address: (c) => c.ip,
	boot: (c) => (c.screen ? Infinity : Date.parse(c.last?.at ?? c.last_seen)),
	next: (c) => (c.next ? `${c.next.label} ${c.next.variant ?? ''}` : '')
};
// by: name, address, boot or next, with a minus from the end
export function sortClients(list, by) {
	const key = sorts[by.replace('-', '')], way = by[0] === '-' ? -1 : 1;
	return list
		.map((c) => [key(c), c])
		.sort(([a, x], [b, y]) => !a - !b || way * (typeof a === 'string' ? byText(a, b) : a < b ? -1 : +(a > b)) || (x.mac < y.mac ? -1 : 1))
		.map(([, c]) => c);
}

// the states of Quick install on a machine while it is under way (installNow in install.go)
export const installStates = {
	starting: 'Booting',
	conflict: 'Two installers say that they are this machine',
	waiting: 'Waiting for answers',
	auto: 'Installs itself in a moment',
	answered: 'Waiting for the machine',
	started: 'Starting',
	loading: 'Loading the image',
	writing: 'Writing to the disk',
	finishing: 'Windows starts, this takes a while'
};

// post-install scripts (scriptType in install.go)
export const scriptTypes = { script: 'Script', 'cloud-init': 'cloud-init' };
// how they went (scriptsJSON in report.go)
export const scriptsText = ({ state, failed }) =>
	({ waiting: 'Not finished yet', ok: 'All ran', failed: `Failed: ${failed.join(', ')}`, restarted: 'The machine restarted while they ran', silent: 'No report came' })[state];

export const archs = { bios: 'BIOS', efi: 'UEFI' };

// "Debian 13 (hd0,gpt2)", as GRUB names what it finds, and id for its logo (EntryIcon.svelte). own: a disk that is not one of the machine
export function onDisk(system, own = '') {
	const [, name, dev] = system.match(/^(.*) \(([^()]*)\)$/s) ?? [, system, ''];
	const [, disk, part] = dev.match(/^hd(\d+)(?:,[a-z]+(\d+))?$/) ?? [];
	const place = disk ? `Disk ${+disk + (own && +own.slice(2) < +disk ? 0 : 1)}${part ? `, partition ${part}` : ''}` : dev.replace(/^lvm\//, 'LVM ').replace(/^md\/?/, 'RAID ');
	// with Secure Boot it is the folder of a boot loader: debian
	return { name: /^[a-z]+$/.test(name) ? name[0].toUpperCase() + name.slice(1) : name, place, id: /\bmint\b/i.test(name) ? 'mint' : name.toLowerCase().match(/^[a-z]*/)[0], category: 'disk' };
}

// ms until the page of a machine no longer waits for it: the slowest start in the tests took 3 minutes until its screen was there
export const LATE = 5 * 60_000;

// the machine has a connection to PXEChamp: its boot menu, a Linux or Windows Setup that shows its screen, or our GRUB
export const connected = (c) => !!(c.screen || c.awaits?.here || c.awaits?.setup || ['menu', 'reboots'].includes(c.found?.state));

// startsUntil is when a machine that starts something should have its connection (ms), 0: it starts nothing that gets one
export function startsUntil(c) {
	const loads = c.last?.result === 'loading';
	if (!loads && !(c.awaits && !c.awaits.seen) && c.install?.state !== 'starting' && c.found?.state !== 'starting') return 0;
	return Math.max(...[c.last?.at, !loads && c.awaits?.since].map((t) => Date.parse(t) || 0)) + 2 * 60_000;
}

// it has no connection and starts nothing: it may be off, so it can be woken
export const sleeps = (c) => !connected(c) && startsUntil(c) < Date.now();

// Home Assistant OS starts the small Linux of Quick install, but is an image of its own: its disk is picked at its
// screen, and nothing calls it Quick install
const home = 'Home Assistant OS';
export const atScreen = (c) => [c.last?.label, c.install?.system].includes(home); // also after its restart
export const noQuick = (c) => atScreen(c) || c.last?.label === 'Hardware scan'; // no tab for it
const languageNames = new Intl.DisplayNames('en', { type: 'language', languageDisplay: 'standard' });
const languageName = (tag) => languageNames.of(tag.replace(/-(\w)(\w{3})\b/, (_, a, b) => `-${a.toUpperCase()}${b}`)); // sr-latn-rs
// items for a SearchSelect, of tags as de-de
export const languageItems = (tags) => tags.map((value) => ({ value, label: languageName(value) })).sort((a, b) => a.label.localeCompare(b.label));

export const installName = (c) => (atScreen(c) ? home : c.install?.unattended ? 'Windows Unattended' : 'Quick install');

// Quick install is through, and the firmware starts the disk first
export const NETWORK_FIRST = 'Next boot from here works only when the network comes first in the boot order of its firmware.';
export const networkLate = (c) => c.last?.result === 'installed' && c.last.reason === 'network';
