// What runs on the machines of the demo. Each has show(), what the page gets as the screen (console.go), and key() for
// what somebody types. Up to changed() nobody sees a change.
import { Desktop } from './desktop.js';
import { keymapItems } from '../src/lib/keymaps.js';
import { WindowsSetup } from './windows.js';
import { BLUE, GOLD, GREEN, GREY, RED, Shell, Term, WHITE, cellsOf, paint, rowOf } from './shell.js';

const COLS = 160, ROWS = 50;
export const gb = (n) => `${Math.round(n / 1e9)} GB`;
const text = (rows, x = 0, y = 0, tty = 1) => ({ cols: COLS, rows: Array.from({ length: ROWS }, (_, i) => rows[i] ?? ''), x, y, linux: { tty, graphics: false } });
export const wait = (ms) => new Promise((done) => setTimeout(done, ms));

const prompts = {
	archlinux: [paint(RED, 'root') + '@archiso ~ # ', 'archiso', 'Arch Linux'],
	systemrescue: ['[root@sysrescue ~]# ', 'sysrescue', 'SystemRescue 13.04'],
	'systemrescue-zfs': ['[root@sysrescue ~]# ', 'sysrescue', 'SystemRescue 13.02'],
	alpine: ['localhost:~# ', 'localhost', 'Alpine Linux v3.25'],
	mint: [paint(GREEN, 'mint@mint') + ':~$ ', 'mint', 'Linux Mint 27'],
	nixos: [paint(GREEN, '[nixos@nixos:~]$ '), 'nixos', 'NixOS 26.11'],
	grml: ['root@grml ~ # ', 'grml', 'Grml 2026.12']
};
const persons = { nixos: 'nixos', mint: 'mint' };

// the console has the colors of the theme, not those of a monitor
const ansi = { [GREY]: '0', [WHITE]: '0;1', [GREEN]: '0;1;32', [BLUE]: '0;1;34', [GOLD]: '0;33', [RED]: '0;31' };
const themed = (t) => t.replace(/\x1b\[([\d;]+)m/g, (all, sgr) => `\x1b[${ansi[sgr] ?? sgr}m`);

// the text consoles that a Linux has beside what it shows, and the console of the page
class Linux {
	tty = 1;
	consoles = {};
	constructor(m, entry, changed) {
		const [prompt, host, os] = prompts[entry.id] ?? ['root@demo:~# ', 'demo', entry.name];
		const me = { user: persons[entry.id] ?? 'root', host, os, ip: m.ip, mac: m.mac, reboot: () => setTimeout(() => m.restart(), 800) };
		Object.assign(this, { m, entry, me, prompt, changed });
	}
	console(n) {
		return (this.consoles[n] ??= (() => {
			const term = new Term(COLS, ROWS), shell = new Shell({ ...this.me, exit: () => delete this.consoles[n] }, this.prompt, (t) => term.feed(t));
			shell.start(`This is a demo of PXEChamp: nothing here is real. Try ${paint(GOLD, 'help')}.\n`);
			return { term, shell };
		})());
	}
	key(keys, tty) {
		if (tty) this.tty = tty;
		else if (this.tty === 1) this.main(keys);
		else this.console(this.tty).shell.key(keys);
		this.changed();
	}
	show() {
		if (this.tty === 1) return this.first();
		const { term } = this.console(this.tty);
		return text(term.text, term.x, term.y, this.tty);
	}
	main(keys) {
		this.console(1).shell.key(keys);
	}
	first() {
		const { term } = this.console(1);
		return text(term.text, term.x, term.y);
	}
	// a shell for the console of the page, write gets what it says
	open(write, exit) {
		const shell = new Shell({ ...this.me, exit }, this.prompt, (t) => write(themed(t)));
		shell.start(`This is a demo: nothing here is real. Try ${paint(GOLD, 'help')}.\n`);
		return shell;
	}
	end() {}
}

// the messages of its start, as they were recorded, then its prompt
class Booted extends Linux {
	booting = true;
	async start(...kinds) {
		const { default: frames } = await import('./recorded/boot.json');
		for (const f of kinds.flatMap((k) => frames[k])) {
			if (this.over) return;
			this.frame = f;
			this.changed();
			await wait(450);
		}
		this.booting = false;
		this.ready?.();
		this.changed();
	}
	first() {
		return this.booting ? text(this.frame?.rows ?? [], this.frame?.x, this.frame?.y) : super.first();
	}
	main(keys) {
		if (!this.booting) super.main(keys);
	}
	end() {
		this.over = true;
	}
}

class Mint extends Booted {
	home = '/home/mint/Desktop';
	ready() {
		this.desktop = new Desktop(this.me, this.changed);
		this.desktop.draw();
	}
	first() {
		return this.booting ? super.first() : { cols: 0, rows: [], x: 0, y: 0, linux: { tty: 1, graphics: true } };
	}
	main() {}
	input(bytes) {
		if (this.tty === 1) this.desktop?.input(bytes);
	}
	tiles(seen) {
		return this.tty === 1 && this.desktop ? this.desktop.tiles(seen) : null;
	}
	get pix() {
		return this.desktop?.pix;
	}
}

// The text installer of Debian: its first pages. Lists take up and down, fields what is typed, Enter goes on
class Debian extends Linux {
	page = -1;
	async start() {
		this.prompt = '~ # ';
		const { default: d } = await import('./recorded/debian.json');
		this.recorded = d;
		this.pages = d.pages.map((p) => ({ x: p.x, y: p.y, cells: p.rows.map(cellsOf) }));
		await wait(700);
		this.turn(0);
	}
	// the marked part of the list on this page, null: it has a field
	mark() {
		const p = this.pages[this.page], y = p.cells.findIndex((r) => r.some(([c, s]) => s.endsWith('48;2;170;0;0')));
		return y < 0 ? null : { y, from: p.cells[y].findIndex(([, s]) => s.endsWith('48;2;170;0;0')), to: p.cells[y].findLastIndex(([, s]) => s.endsWith('48;2;170;0;0')) };
	}
	turn(page) {
		this.page = page;
		this.changed();
	}
	async next() {
		if (this.page === this.pages.length - 1) return this.last();
		if (this.page === 2) {
			const to = this.page + 1;
			for (const f of this.recorded.progress) {
				if (this.over) return;
				this.busy = f;
				this.changed();
				await wait(250);
			}
			this.busy = null;
			return this.turn(to);
		}
		this.turn(this.page + 1);
	}
	last() {
		const { cells } = this.pages[this.page];
		cells[ROWS - 1] = cellsOf(`\x1b[0;38;2;255;255;255;48;2;0;0;170m${'The demo of this installer ends here. Pick what to start above, then Reboot.'.padEnd(COLS)}`);
		this.changed();
	}
	main(keys) {
		if (this.page < 0 || this.busy) return;
		const p = this.pages[this.page];
		for (const [k] of keys.matchAll(/\x1b\[[A-Z]|\x1b|[^]/gu)) {
			const mark = this.mark();
			if (k === '\r') return void this.next();
			if (k === '\x1b' && this.page) return this.turn(this.page - 1);
			if (mark && (k === '\x1b[A' || k === '\x1b[B')) {
				const to = mark.y + (k === '\x1b[A' ? -1 : 1), row = p.cells[to];
				if (!row || !row.slice(mark.from, mark.to).some(([c]) => /[\p{L}]/u.test(c))) continue;
				for (let x = mark.from; x <= mark.to; x++) [row[x][1], p.cells[mark.y][x][1]] = [p.cells[mark.y][x][1], row[x][1]];
				p.y = to;
			} else if (!mark && k >= ' ' && k !== '\x7f' && k.length === 1 && p.cells[p.y][p.x]?.[0] === '_') p.cells[p.y][p.x++][0] = k;
			else if (!mark && (k === '\x7f' || k === '\b') && !/[ │]/.test(p.cells[p.y][p.x - 1]?.[0])) p.cells[p.y][--p.x][0] = '_';
		}
	}
	first() {
		if (this.busy) return text(this.busy.rows, this.busy.x, this.busy.y);
		const p = this.pages?.[this.page];
		return p ? text(p.cells.map(rowOf), p.x, p.y) : text([]);
	}
	end() {
		this.over = true;
	}
}

// a number as install.sh draws the seconds
const digits = ['75557', '26227', '71747', '71717', '55711', '74717', '74757', '71111', '75757', '75717'];
const bigDigits = (n) => [0, 1, 2, 3, 4].map((y) => [...String(n)].map((d) => [4, 2, 1].map((x) => (digits[d][y] & x ? '██' : '  ')).join('')).join('  '));

// Quick install, drawn as install.sh does. m.install is how far it is, for the web UI too
class Quick extends Linux {
	at = 0;
	async start() {
		await wait(1200);
		if (this.over) return;
		this.m.readHardware();
		this.m.offerInstall();
	}
	box(...lines) {
		const wide = 74, line = (s) => paint(GOLD, '│') + s + ' '.repeat(Math.max(0, wide - s.replace(/\x1b\[[\d;]*m/g, '').length)) + paint(GOLD, '│');
		return [paint(GOLD, `┌${'─'.repeat(wide)}┐`), ...lines.map((l) => line(' ' + l)), paint(GOLD, `└${'─'.repeat(wide)}┘`)];
	}
	first() {
		const i = this.m.install, o = i?.offer;
		if (!o) return text([]);
		const bar = (label, percent) => `  ${label.padEnd(16)} ${String(percent).padStart(4)} % ` + paint(GOLD, '█'.repeat(percent / 2)) + '░'.repeat(50 - Math.floor(percent / 2));
		const system = o.systems.find((s) => s.id === (i.answers?.image ?? o.image))?.label ?? '';
		if (i.state === 'waiting') {
			const d = o.disks[0];
			const home = o.systems[0].whole;
			const facts = home ? { Disk: `${d.name}  ${gb(d.size)}  ${d.model}` } : { System: system, Disk: `${d.name}  ${gb(d.size)}  ${d.model}`, Name: i.proposed, User: o.image.split('-')[0], Password: o.password || 'saved in the web UI', 'SSH keys': o.defaults.key_list?.length || 'none', Network: 'DHCP', 'Time zone': 'Europe/Berlin', Keyboard: 'English (US)' };
			const rows = [...this.box(paint(WHITE, home ? system : 'PXEChamp Quick install'), `${home ? '' : `${system}, `}IP ${this.m.ip}`), ''];
			for (const [k, v] of Object.entries(facts)) rows.push(`  ${k.padEnd(10)} ${paint(WHITE, v)}`);
			rows.push('', ...['Install', 'Stop'].map((l, n) => (n === this.at ? paint(GOLD, '> ' + l) : '  ' + l)), '', home ? '  Up and Down, Enter' : '  Up and Down, Enter. Or answer in the web UI.');
			return text(rows, 0, rows.length - 4 + this.at);
		}
		if (i.state === 'auto') {
			const { system, hostname, disk, answers: a } = i.plan, left = this.m.left();
			const rows = [...this.box(paint(WHITE, 'PXEChamp Quick install'), `${system}, IP ${this.m.ip}`), ''];
			for (const [k, v] of Object.entries({ System: system, Disk: `${a.disk}  ${disk}`, Name: hostname, User: a.user, 'Time zone': a.timezone, Keyboard: keymapItems([a.keymap])[0].label })) rows.push(`  ${k.padEnd(10)} ${paint(WHITE, v)}`);
			rows.push('', ...bigDigits(left).map((l) => '  ' + paint(GOLD, l)), '', paint(GOLD, `  Erases ${a.disk}, ${disk}`), paint(WHITE, `  in ${left} s. Press any key to cancel.`));
			return text(rows, 0, rows.length);
		}
		if (i.state === 'done')
			return text([...this.box(`${system} is on ${i.answers.disk}, in ${i.took} seconds.`, '', 'Let the machine boot from its disk.', ...(o.systems[0].whole ? ['Some minutes later, open http://homeassistant.local'] : [])), `  It restarts in ${i.left}`], 18, o.systems[0].whole ? 6 : 5);
		const rows = [...this.box(paint(WHITE, `Installing ${system}`), `${i.answers.hostname}, on ${i.answers.disk}`), ''];
		if (i.state === 'loading' || i.state === 'writing') rows.push(bar('Loading', i.state === 'writing' ? 100 : i.percent));
		if (i.state === 'writing') rows.push(bar(`Writing to ${i.answers.disk}`, i.percent));
		return text(rows, 0, rows.length);
	}
	main(keys) {
		const i = this.m.install;
		if (i?.state === 'auto') return this.m.cancel();
		if (i?.state !== 'waiting') return;
		if (keys === '\x1b[A') this.at = 0;
		else if (keys === '\x1b[B') this.at = 1;
		else if (keys === '\r' && this.at) this.m.restart();
		else if (keys === '\r') this.m.doInstall({ image: i.offer.image, disk: i.offer.disks[0].name, hostname: i.offer.systems[0].whole ? 'homeassistant' : i.proposed, user: i.offer.image.split('-')[0], password: i.offer.password, address: '' });
	}
	end() {
		this.over = true;
	}
}

// The hardware test: a long one goes on as it is, one that somebody starts here is over in a minute
class Hardware extends Linux {
	start(minutes, test) {
		this.m.readHardware();
		if (this.m.hwtest) this.m.hwtests = [this.m.hwtest, ...this.m.hwtests].slice(0, 4);
		const t = (this.m.hwtest = test ?? { minutes, seconds: 0, temp: 48, hottest: 48, failures: [], warnings: [], disks: this.m.disks });
		Object.assign(t, { state: 'running', silent: false });
		const step = test ? 1 : Math.max(1, minutes);
		this.timer = setInterval(() => {
			t.seconds += step;
			t.temp = Math.round(Math.min(74, t.temp + 1) + Math.random() * 3 - 1.5);
			t.hottest = Math.max(t.hottest, t.temp);
			if (t.seconds >= minutes * 60) this.stop(t.warnings.length ? 'warnings' : 'passed');
			else if (t.seconds % 5 === 0 || step > 1) this.report();
			this.changed();
		}, 1000);
		this.report();
	}
	report() {
		this.m.hwtest.at = new Date().toISOString();
		this.m.news();
	}
	stop(state) {
		clearInterval(this.timer);
		this.m.hwtest.state = state;
		this.report();
	}
	first() {
		const t = this.m.hwtest, running = t.state === 'running', left = Math.max(0, t.minutes * 60 - t.seconds), clock = (s) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, '0')}`;
		const bar = (rgb, lines) => ['', ...lines, ''].map((l) => `\x1b[0;1;38;2;255;255;255;48;2;${rgb}m${('   ' + l).padEnd(COLS)}`);
		const big = ['████   ███   ████  ████', '█   █ █   █ █     █', '████  █████  ███   ███', '█     █   █     █     █', '█     █   █ ████  ████'];
		const row = (k, v) => ` ${k.padEnd(21)}${v}`;
		const top = running ? bar('0;0;170', [clock(left) + ' left']) : t.state === 'stopped' ? bar('170;85;0', ['STOPPED: no result']) : bar(t.warnings.length ? '170;85;0' : '0;128;0', t.warnings.length ? [...big.slice(0, 4), big[4] + '   with warnings'] : big);
		const words = { ok: paint(GREEN, 'OK  '), warn: paint(GOLD, 'WARN') };
		return text([' ' + paint(WHITE, 'PXEChamp hardware test'), ...top, '', ...t.warnings.map((w) => ' ' + w), row('CPU temperature', running ? `${t.temp} °C now, ${t.hottest} °C highest` : `${t.hottest} °C highest`),
			row('Slowed by heat', 'no'), row('Errors in the test', 'none'), row('Memory errors (ECC)', 'none'), row('Machine checks', 'none'), row('PCIe errors', 'none'), '',
			...t.disks.map((d) => ` ${words[d.health] ?? '    '} ${d.name.padEnd(9)} ${d.model}, ${d.values}`), '', running ? ` 14.9 of 15.6 GiB RAM, 8 CPUs, ${t.minutes} min. Ctrl-C stops.` : ` 14.9 of 15.6 GiB RAM and 8 CPUs, tested for ${clock(t.seconds)} min.`], 0, 24);
	}
	main(keys) {
		if (keys.includes('\x03') && this.m.hwtest.state === 'running') this.stop('stopped');
	}
	end() {
		if (this.m.hwtest.state === 'running') this.stop('stopped');
	}
}

// What is in the machine, as entries/hwinfo/install.sh shows it
class HardwareInfo extends Linux {
	start() {
		this.m.readHardware();
		this.m.news();
	}
	first() {
		const { rows } = this.m.hardware;
		return text([' ' + paint(GOLD, 'PXEChamp'), '', ...[{ label: 'Machine', value: this.m.model }, ...rows].map((r, i, all) => ` ${(r.label === all[i - 1]?.label ? '' : r.label).padEnd(13)}${r.value}`),
			'', ' It is on the page of this machine now.', '', ` ${paint(WHITE, 'R')} restarts the machine, ${paint(WHITE, 'O')} turns it off.`]);
	}
	main(keys) {
		if (/r/i.test(keys)) this.m.restart();
		else if (/o/i.test(keys)) this.m.turnOff();
	}
}

// an image that was not recorded
class Missing extends Linux {
	first() {
		return text(['', `  ${paint(WHITE, this.m.last.label)} runs here on a real machine.`, '', '  The demo has no recording of it. Pick one of these above, then Reboot:', '', ...['Debian Trixie', 'Linux Mint', 'Quick install', 'Windows Unattended', 'Hardware test', 'Arch Linux'].map((n) => `  ${paint(BLUE, '•')} ${n}`)], 0, 11);
	}
	main() {}
}

// starts what runs after entry was loaded, null: the web UI can not show it
export function startSystem(m, entry, variant, changed, test) {
	if (entry.screen === 'no') return null;
	const make = (Kind, ...args) => {
		const s = new Kind(m, entry, changed);
		s.start?.(...args);
		return s;
	};
	if (entry.tags?.includes('windows')) return make(WindowsSetup, variant === 'unattended');
	if (entry.id === 'hwinfo') return make(HardwareInfo);
	if (entry.files === 'quick-install') return make(Quick);
	if (entry.id === 'hwtest') return make(Hardware, { '1-min': 1, '5-min': 5, '1-h': 60, '8-h': 480 }[variant] ?? 20, test);
	if (entry.id === 'mint') return make(Mint, ...(test ? [] : ['casper', 'systemd']));
	if (/^debian-/.test(entry.id)) return make(Debian);
	if (entry.id in prompts) return make(Booted, /^(arch|systemrescue)/.test(entry.id) ? 'arch' : 'systemd');
	return make(Missing);
}
