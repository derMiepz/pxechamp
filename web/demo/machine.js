// A made-up machine: it boots, shows the menu, loads and runs something, and tells all of it as a real one does.
import { GREY, WHITE, paint } from './shell.js';
import { gb, startSystem } from './systems.js';

const home = (i) => i.offer.systems[0]?.whole; // Home Assistant OS

const MENU = 84, LINES = 37, TEAL = '0;38;2;0;170;170', MARKED = '0;38;2;26;20;8;48;2;232;176;32';
const now = () => new Date().toISOString();
const words = 'apple bird boat bread bush cake chip cloud crab fern flag fog frog juice kiwi lake leaf moon pen plum rice rose ruby snow'.split(' ');
const any = (list) => list[Math.floor(Math.random() * list.length)];
const password = () => `${any(words)}-${any(words)}-${any(words)}-${10 + Math.floor(Math.random() * 90)}`;
class Over extends Error {}

export class Machine {
	log = [];
	view = null; // the menu, what it loads, or the system that runs
	last = null;
	next = '';
	plan = undefined; // it installs itself (zerotouch.go)
	stopped = ''; // why it did not
	name = '';
	notes = '';
	macs = [];
	boots = []; // before the last one
	logs = {}; // of those, by their key
	installed = null;
	known = Date.now() - 86400_000; // when something has read the disks, 0: nothing yet
	hardware = null;
	hwtests = []; // before the last one
	awaits = null;
	wake = null;
	found = null; // by Start a broken system
	added = false; // by hand, until it boots from here
	answered = 0; // when Add machine found it
	sockets = new Set();
	run = 0;
	constructor(server, facts) {
		Object.assign(this, { server, arch: 'efi', hostname: '', model: '', serial: '', maker: '', disks: [], last_seen: now(), drives: [{ size: 500107862016, model: 'Demo SSD 500GB sata', serial: `DEMO${facts.mac.slice(-2)}01`, has: [] }], ...facts });
	}
	news() {
		this.server.send('machine', {});
	}
	note(source, text, bad = false) {
		this.last_seen = now();
		this.log.push({ at: now(), source, text, bad });
		this.news();
	}
	json() {
		const { mac, hostname, ip, arch, maker, model, serial, last_seen, last, hwtest, awaits, wake, name, notes, macs, found, added } = this;
		const t = this.next ? this.server.target(this.next) : null, i = this.install;
		return structuredClone({ mac, hostname, ip, arch, maker, model, serial, last_seen, last, hwtest, name, notes, macs, awaits: awaits ?? undefined, wake: wake ?? undefined, found: found ?? undefined, added: added || undefined, off: !this.view && !found && Date.now() - Date.parse(added ? this.answered : last_seen) > 5 * 60_000, needs_key: false,
			next: t && { id: this.next, label: t.entry?.name ?? this.next, variant: t.variant?.label, problem: t.problem }, screen: !!this.view?.menu, plan: this.plan && { ...this.plan, answers: undefined, own: undefined }, stopped: this.stopped || undefined,
			install: i ? { state: i.state, stops: i.state === 'auto' || undefined, ...(i.state === 'auto' && { left: this.left(), erases: i.plan.disk }), percent: i.percent, unattended: !!i.windows || undefined, seconds: Math.floor((Date.now() - i.began) / 1000), hostname: i.answers?.hostname, system: i.state === 'auto' ? i.plan.system : i.offer?.systems.find((s) => s.id === i.answers?.image)?.label } : undefined });
	}

	// --- the screen ---
	see(view) {
		this.view?.end?.();
		this.view = view;
		this.show();
		this.news();
	}
	show = () => {
		for (const s of this.sockets) s.show();
	};
	// the picture behind the menu, as the server names it
	picture = (kind) => `/api/splash/${encodeURIComponent(this.splash)}?${kind}`;

	stopPlan(why) {
		this.plan = undefined;
		this.next = '';
		this.stopped = why;
		this.note('MENU', 'Did not install itself: ' + why, true);
	}

	// what is under way ends when something else begins: sleep throws then
	begin() {
		const mine = ++this.run;
		return (ms) => new Promise((done, stop) => setTimeout(() => (this.run === mine ? done() : stop(new Over())), ms));
	}
	do(job) {
		job(this.begin()).catch((e) => {
			if (!(e instanceof Over)) throw e;
		});
	}

	boot(first = 1500, waits = false) {
		this.do(async (sleep) => {
			await sleep(first);
			this.splash = any(this.server.state.splash.filter((p) => p.on)).name;
			if (this.install?.state !== 'finishing') this.install = undefined; // else Windows starts from the disk now
			this.found = undefined;
			this.added = false;
			this.arch ||= 'efi';
			this.keepLog();
			if (this.wake) this.wake.came = 'network';
			const [firmware, file] = this.arch === 'bios' ? ['BIOS', 'undionly.kpxe'] : ['UEFI', 'snponly-signed-shim.efi'];
			this.note('DHCP', `${firmware} firmware asked for a boot file: ${file}`);
			this.note('TFTP', `${file} sent, 1.0 MiB in 180ms`);
			await sleep(1600);
			this.note('DHCP', 'iPXE asked for a boot file: boot.ipxe');
			this.awaits = this.wake = null;
			this.note('MENU', 'Menu loaded');
			const wish = this.next;
			this.next = '';
			const t = wish ? this.server.target(wish, this.arch) : null;
			if (t && !t.problem) return this.note('MENU', `Next boot: ${t.label}`), this.load(t, true);
			if (t && this.plan) this.stopPlan(`${t.entry?.name ?? t.label} ${t.problem}`);
			if (t) (this.last = { label: t.label, at: now(), result: 'skipped', reason: `${t.entry?.name ?? t.label}${t.variant ? ' · ' + t.variant.label : ''} ${t.problem}` }), this.note('MENU', `Next boot skipped: ${t.label} ${t.problem}`, true);
			if (!wish && waits) this.note('MENU', 'The menu waits');
			this.menu(this.install ? 3 : !wish && waits ? 600 : this.server.state.settings.menu_timeout);
		});
	}
	// as endLog in logs.go
	keepLog() {
		if (this.log.length && this.last?.label !== this.server.entry('local').name) this.last && (this.last.log = this.addLog(this.log));
		this.log = [];
	}
	addLog(lines) {
		const key = Date.parse(lines[0].at);
		this.logs[key] = lines;
		return key;
	}
	remember() {
		if (this.last) this.boots = [{ ...this.last }, ...this.boots].slice(0, 100);
	}
	// what the hardware test, Quick install and hwinfo read
	readHardware() {
		const rows = { CPU: ['Demo CPU, 4 cores, 8 threads'], RAM: ['16 GB, 1 of 2 slots used'], 'RAM slots': ['DIMM 1: 16 GB DDR4 3200 MT/s', 'DIMM 2: empty'], Disks: this.planDisks().map((d) => `${d.name}: ${gb(d.size)} ${d.model.replace(/ \w+$/, '')}, ${d.serial}`), Graphics: ['Demo graphics'], Network: [`eno1: ${this.mac}`], Mainboard: [this.model], BIOS: ['1.0, 2026-01-15'], 'Secure Boot': ['off'], TPM: ['2.0'] };
		this.known = Date.now();
		this.hardware = { at: now(), rows: Object.entries(rows).flatMap(([label, values]) => values.map((value) => ({ label, value }))) };
	}
	turnOff() {
		this.last_seen = now();
		this.awaits = null;
		this.see(null);
	}
	wakeUp() {
		this.wake = { at: now(), came: '' };
		this.news();
		this.boot(4000, true);
	}
	// web: somebody clicked Reboot, else it does so by itself
	restart(web) {
		const linux = !this.view?.menu;
		this.awaits = { since: now(), seen: true, here: false, restart: 'network' };
		if (this.found) this.found = { state: 'reboots', systems: [] };
		if (this.install?.state === 'auto') this.stopPlan('the machine restarted before the installation began');
		this.install = undefined;
		this.see(null);
		if (linux && web) this.note(this.found ? 'MENU' : 'LINUX', 'Rebooted in the web UI');
		this.boot(4000, web);
	}
	menu(seconds) {
		this.see(new Menu(this, seconds));
	}
	// wished: it is the next boot. Anything else takes the plan back
	load(t, wished) {
		if (this.plan && !wished) this.stopPlan('somebody has started something else there');
		this.do(async (sleep) => {
			const { entry, variant, label } = t, local = entry?.id === 'local';
			this.remember();
			const windows = variant?.id.endsWith('/unattended') && variant.id.split('/')[0];
			if (!local || this.install?.state !== 'finishing') this.install = undefined;
			this.last = { label: local ? entry.name : label, at: now(), result: '', reason: '' };
			if (local || (!entry?.downloads && !entry?.iso)) {
				this.awaits = null;
				if (entry?.id === 'netinfo') return this.see(new Info(this));
				if (entry?.id === 'start-system') this.found = { state: 'starting', systems: [] };
				this.see(null);
				if (this.install) return await sleep(6000), this.windowsIsThere();
				if (this.found) await sleep(4000), this.asks(['Fedora Linux 44 (hd0,gpt3)', 'Windows (hd0,gpt1)']);
				return;
			}
			this.last.result = 'loading';
			const quick = entry.files === 'quick-install'; // or Home Assistant OS
			if (quick && entry.id !== 'hwinfo') this.install = { state: 'starting', percent: 0, began: Date.now() };
			if (windows) this.install = { state: 'starting', percent: 0, began: Date.now(), windows };
			if (entry.screen !== 'no') this.awaits = { since: now(), seen: false, here: false, windows: isWindows(entry) || undefined };
			const files = isWindows(entry) ? [['wimboot', 0.1], ['BCD', 0.1], ['boot.sdi', 3], ['boot.wim', 486]] : /^debian-/.test(entry.id) ? [['linux', 11.6], ['initrd.gz', 39.8]] : quick ? [['linux', 11.8], ['initrd.img', 21.4], ['kernel-image.udeb', 2.1], ['ext4-modules.udeb', 0.4], ['nic-modules.udeb', 3.3], ['scsi-modules.udeb', 1.2]] : [['vmlinuz', 15.5], ['initrd.img', 78]];
			const view = new Loading(this);
			this.see(view);
			await sleep(700);
			for (const [name, size] of files) {
				view.lines.push(`${this.server.state.server.base}/files/${entry.files}/${name}... `);
				for (let p = 0; p < 100; p += Math.max(3, 220 / Math.max(size, 8))) {
					view.percent = Math.floor(p);
					this.show();
					await sleep(140);
				}
				view.percent = null;
				view.lines.push(view.lines.pop() + 'ok');
				this.show();
				this.note('HTTP', `${name} sent, ${size.toFixed(1)} MiB in ${Math.max(1, Math.round(size / 12))}s`);
			}
			await sleep(400);
			this.last.result = 'loaded';
			if (this.awaits) this.awaits.since = now();
			this.see(null);
			await sleep(1800);
			this.runs(entry, variant);
		});
	}
	// a system runs. test: a hardware test that goes on, or true: it runs for a while already
	runs(entry, variant, test) {
		const system = startSystem(this, entry, variant?.id.split('/')[1], this.show, test);
		if (!system) return this.news();
		this.awaits = system.windows ? { since: now(), seen: true, here: false, windows: true, setup: true } : { since: now(), seen: true, here: true };
		this.see(system);
		if (!test) this.note('LINUX', `Screen of ${system.windows ? 'Windows Setup' : 'Linux'} connected`);
	}

	// --- Start a broken system: its GRUB asks which one (startsystem.go) ---
	asks(systems) {
		this.found = { state: 'menu', systems };
		this.note('MENU', 'Found on the disks: ' + systems.join(', '));
	}
	start(system) {
		if (!this.found?.systems.includes(system)) return;
		this.do(async (sleep) => {
			await sleep(900);
			this.found = { state: 'started', systems: [system] };
			this.note('MENU', 'Picked here: ' + system);
		});
	}

	// --- Quick install ---
	// as Linux or Windows names them
	planDisks(windows) {
		let sd = 0, nvme = 0;
		return this.drives.map((d, i) => (windows ? { ...d, name: `Disk ${i}`, model: d.model.replace(/ \w+$/, '') } : { ...d, name: d.model.endsWith(' nvme') ? `nvme${nvme++}n1` : 'sd' + 'abc'[sd++] }));
	}
	// one of them as the page for zero touch gets it
	pickable = () => (this.known ? this.drives : []).map((d) => ({ key: `${d.size}|${d.model}|${d.serial}`, text: `${gb(d.size)} ${d.model.replace(/ \w+$/, '')} ${d.serial}`, has: d.has }));
	offerInstall() {
		this.known = Date.now();
		if (this.install?.windows) return this.offerWindows(this.install.windows);
		const q = this.server.entry('quick-install'), d = this.server.defaults;
		const own = this.last.label === 'Home Assistant OS' && { id: 'homeassistant', label: 'Home Assistant OS', whole: true };
		const systems = own ? [own] : q.systems.filter((s) => s.picked && s.installed_at).map((s) => ({ id: s.file.replace('.qcow2', ''), label: s.name }));
		const image = systems[0]?.id ?? '';
		Object.assign((this.install ??= { began: Date.now() }), { id: password(), state: 'waiting', percent: 0, proposed: `${image.split('-')[0]}-${Math.random().toString(16).slice(2, 6)}` });
		this.install.offer = { machine: this.model, mac: this.mac, image, address: this.ip + '/24', gateway: '192.0.2.1', dns: '192.0.2.1', systems, disks: this.planDisks(),
			keymaps: this.server.keymaps, zones: Intl.supportedValuesOf('timeZone'), password: d.saved ? '' : password(), defaults: d };
		this.asksNow();
	}
	offerWindows(id) {
		Object.assign(this.install, { id: password(), state: 'waiting', percent: 0 });
		this.install.offer = { machine: this.model, mac: this.mac, address: '', gateway: '', dns: '', disks: this.planDisks(true), password: password(), ...this.server.windowsOffer(id) };
		this.asksNow();
	}
	asksNow() {
		this.show();
		this.news();
		const { plan } = this, { answers, own } = plan ?? {};
		if (!plan) return;
		this.plan = undefined;
		Object.assign(this.install, { state: 'auto', goes: Date.now() + 30_000, plan }); // planSettles
		this.do(async (sleep) => {
			while (this.left()) {
				this.show();
				await sleep(1000);
				if (this.install?.state !== 'auto') return; // somebody cancelled it
			}
			if (own && own.disks[0] !== answers.disk) {
				this.install.state = 'waiting';
				this.show();
				return this.stopPlan(`the answer file erases ${own.disks[0]}, and the picked disk is ${answers.disk}`);
			}
			this.install.planned = true;
			this.doInstall({ ...answers, password: this.install.offer.password }, own);
		});
	}
	// the seconds until it erases its disk
	left = () => Math.max(0, Math.ceil((this.install.goes - Date.now()) / 1000));
	// any key at the machine
	cancel() {
		this.install.state = 'waiting';
		this.show();
		this.stopPlan('somebody pressed a key at the machine');
	}
	// own: the answer file of a plan, as it was then
	doInstall(answers, own) {
		if (this.install.windows) return this.doWindows(answers, own);
		const i = this.install, { password: typed, ...rest } = answers;
		i.answers = rest;
		if (typed !== i.offer.password) i.offer.password = ''; // what somebody typed is kept nowhere
		this.do(async (sleep) => {
			const began = Date.now(), to = (state, percent = 0) => (Object.assign(i, { state, percent }), this.show(), this.news());
			to('answered');
			await sleep(1200);
			to('started');
			await sleep(1500);
			for (const [state, step] of [['loading', 4], ['writing', 2]])
				for (let p = 0; p <= 100; p += step) {
					to(state, p);
					await sleep(180);
				}
			i.took = Math.round((Date.now() - began) / 1000);
			this.last.result = 'installed';
			this.server.installedLast = rest.image;
			this.stopped = '';
			this.installed = { system: i.offer.systems.find((s) => s.id === rest.image)?.label ?? '', hostname: rest.hostname, at: now(), scripts: rest.scripts?.length ? { state: 'waiting', failed: [] } : null };
			const { installed } = this;
			if (installed.scripts) setTimeout(() => ((installed.scripts.state = 'ok'), this.news()), 12_000);
			for (i.left = home(i) ? 10 : 3; i.left; i.left--) {
				to('done', 100);
				await sleep(1000);
			}
			this.holds(rest, (size) => [`1 ${Math.floor(size / 2 ** 30)}G ext4 root`, '15 124M vfat'].map((p) => rest.disk + (/\d$/.test(rest.disk) ? 'p' : '') + p));
			this.hostname = rest.hostname;
			this.remember();
			this.last = { label: this.server.entry('local').name, at: now(), result: '', reason: '' };
			this.awaits = null;
			this.see(null);
			this.note('MENU', 'Menu choice: ' + this.last.label);
		});
	}
	// about 20 seconds: Setup writes, the machine restarts, and the new Windows says that it is there (windowsIsThere)
	doWindows(answers, own) {
		const i = this.install, { password: typed, ...rest } = answers;
		own ??= i.offer.defaults.answer_files?.find((f) => rest.image === `file:${f.id}`);
		i.answers = own ? { ...rest, hostname: own.name, user: '' } : rest;
		if (own || typed !== i.offer.password) i.offer.password = '';
		i.own = !!own;
		this.do(async (sleep) => {
			const to = (state, percent = 0) => (Object.assign(i, { state, percent }), this.show(), this.news());
			to('answered');
			await sleep(1000);
			to('started');
			await sleep(1000);
			for (let p = 0; p <= 100; p += 2) {
				to('writing', p);
				await sleep(150);
			}
			// as unattend.xml parts it
			this.holds(rest, (size) => (this.arch === 'bios' ? ['524 MB NTFS', `${gb(size - 524e6)} NTFS`] : ['315 MB EFI system partition', '17 MB Microsoft reserved partition', `${gb(size - 332e6)} Basic data partition`]));
			Object.assign(i, { state: 'finishing', percent: 0 });
			this.awaits = { since: now(), seen: true, here: false, windows: true };
			this.see(null);
			this.boot(1500);
		});
	}
	windowsIsThere() {
		const i = this.install, { hostname, image } = i.answers;
		if (i.own) return; // that one does not tell
		i.state = 'done';
		this.hostname = hostname;
		this.stopped = '';
		this.installed = { system: i.offer.systems.find((s) => s.id === image).label, hostname, at: now(), scripts: null };
		this.last_seen = now();
		this.news();
	}
	// what is on the disk of an installation now, has: of its size
	holds({ disk }, has) {
		const at = this.planDisks(!!this.install.windows).findIndex((d) => d.name === disk);
		if (at >= 0) this.drives[at] = { ...this.drives[at], has: has(this.drives[at].size) };
	}
}

const isWindows = (e) => !!e.tags?.includes('windows');

const page = (rows, x, y, picture) => ({ cols: MENU, rows: Array.from({ length: LINES }, (_, i) => rows[i] ?? ''), x, y, picture });

class Loading {
	menu = true;
	lines = [];
	percent = null;
	constructor(m) {
		this.m = m;
	}
	show() {
		const rows = this.lines.slice(-LINES + 1);
		if (this.percent !== null) rows.push(rows.pop() + `${String(this.percent).padStart(2)}%`);
		return page(rows, rows.at(-1)?.length ?? 0, Math.max(0, rows.length - 1), this.m.picture('loading'));
	}
	key() {}
}

class Info extends Loading {
	show() {
		return page([`net0: ${this.m.ip}/255.255.255.0`, 'net0: gateway 192.0.2.1', 'Press any key to go back to the menu'], 36, 2, this.m.picture('menu'));
	}
	key() {
		this.m.menu(0);
	}
}

// The boot menu (menu.go): what is on, in its groups. t has the options
class Menu {
	menu = true;
	at = 0;
	from = 0;
	advanced = false;
	constructor(m, seconds) {
		Object.assign(this, { m, left: seconds });
		this.list();
		if (seconds) this.timer = setInterval(() => this.tick(), 1000);
	}
	tick() {
		if (--this.left > 0) return this.m.show();
		this.stay();
		this.pick(this.items[this.at]);
	}
	stay() {
		clearInterval(this.timer);
		this.left = 0;
	}
	end() {
		clearInterval(this.timer);
	}
	list() {
		const { server, arch } = this.m;
		this.title = this.advanced ? 'PXEChamp: Advanced' : 'PXEChamp';
		this.rows = [];
		let group = '';
		const images = server.menu(arch), scan = images.find((e) => e.id === 'hwinfo'), test = scan && images.find((e) => e.id === 'hwtest');
		for (const e of images) {
			if (e.category !== group) this.rows.push({}, { head: (group = e.category)[0].toUpperCase() + group.slice(1) });
			if (test && e === scan) this.rows.push({ entry: test, scan, choices: test.variants, label: 'Hardware  >' }); // both on one page
			if (test && (e === scan || e === test)) continue;
			const choices = this.advanced ? e.advanced : e.variants;
			this.rows.push({ entry: e, choices, label: server.label(e) + (choices?.length ? '  >' : '') });
		}
		this.rows.push({}, { t: true, label: this.advanced ? '[t] = back to the normal menu' : '[t] = advanced options' });
		this.fresh();
	}
	sub({ entry, choices, scan }) {
		this.title = scan ? 'Hardware' : this.m.server.label(entry);
		this.rows = [...(scan ? [{ entry: scan, label: 'Show hardware' }] : this.advanced ? [{ entry, label: 'Start normally' }] : []), ...choices.map((v) => ({ entry, variant: v, label: (scan ? 'Test ' : '') + v.label })), {}, { back: true, label: 'Back' }];
		this.fresh();
		this.at = Math.max(0, this.items.findIndex((i) => i.variant?.id === 'hwtest/20-min')); // its default
		this.in = true;
	}
	fresh() {
		this.items = this.rows.filter((r) => r.label);
		this.at = this.from = 0;
		this.in = false;
	}
	pick(item) {
		if (item.t) return (this.advanced = !this.advanced), this.list();
		if (item.back) return this.list();
		if (item.choices?.length) return this.sub(item);
		const t = this.m.server.target(item.variant?.id ?? item.entry.id);
		this.m.note('MENU', `Menu choice: ${t.label}`);
		this.m.load(t);
	}
	key(keys) {
		this.used = true;
		for (const [k] of keys.matchAll(/\x1b\[[A-Z]|\x1b|[^]/gu)) {
			this.stay();
			if (k === '\x1b[A') this.at = Math.max(0, this.at - 1);
			else if (k === '\x1b[B') this.at = Math.min(this.items.length - 1, this.at + 1);
			else if (k === '\r') this.pick(this.items[this.at]);
			else if (k === 't' && !this.in) this.pick({ t: true });
			else if (k === '\x1b' && this.in) this.list();
			if (this.m.view !== this) return;
		}
		this.m.show();
	}
	show() {
		const room = LINES - 4, y = this.rows.indexOf(this.items[this.at]);
		this.from = Math.max(0, Math.min(this.from, y), y - room + 1);
		const rows = ['', ' '.repeat(Math.floor((MENU - this.title.length) / 2)) + paint(WHITE, this.title), ''];
		this.rows.slice(this.from, this.from + room).forEach((r, i) => {
			if (r.head) rows.push(` \x1b[${TEAL}m  ${r.head}`);
			else if (!r.label) rows.push('');
			else if (this.from + i === y) rows.push(` \x1b[${MARKED}m  ${r.label.padEnd(75)}${(this.left ? `(${this.left})` : '').padEnd(5)}`);
			else rows.push(` \x1b[${GREY}m  ${r.label}`);
		});
		return page(rows, 1, 3 + y - this.from, this.m.picture('menu'));
	}
}
