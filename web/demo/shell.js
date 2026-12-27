// A terminal and a shell that knows a handful of commands: for the console, for the screen of a Linux in text mode
// and for the terminal on the desktop of Linux Mint.

export const GREY = '0;38;2;170;170;170', WHITE = '0;1;38;2;255;255;255', GREEN = '0;1;38;2;85;255;85', BLUE = '0;1;38;2;85;85;255', GOLD = '0;38;2;232;176;32', RED = '0;38;2;255;85;85';
export const paint = (sgr, text) => `\x1b[${sgr}m${text}\x1b[${GREY}m`;

// a row as the server sends it (console.go), from [character, colors] each
export function rowOf(cells) {
	let last, row = '';
	for (const [c, sgr] of cells) {
		if (sgr !== last) row += `\x1b[${(last = sgr)}m`;
		row += c;
	}
	return row;
}
export function cellsOf(row) {
	const cells = [];
	let sgr = GREY;
	for (const [, change, c] of row.matchAll(/\x1b\[([\d;]*)m|([^])/gu)) change === undefined ? cells.push([c, sgr]) : (sgr = change);
	return cells;
}

export class Term {
	constructor(cols, rows) {
		Object.assign(this, { cols, count: rows, x: 0, y: 0, sgr: GREY, rows: [[]] });
	}
	feed(text) {
		for (const [t] of text.matchAll(/\x1b\[[\d;]*[A-Za-z]|[^]/gu)) {
			if (t.endsWith('m') && t[0] === '\x1b') this.sgr = t.slice(2, -1);
			else if (t === '\x1b[2J') (this.rows = [[]]), (this.x = this.y = 0);
			else if (t[0] === '\x1b') continue;
			else if (t === '\r') this.x = 0;
			else if (t === '\b') this.x = Math.max(0, this.x - 1);
			else if (t === '\n') this.down();
			else {
				if (this.x >= this.cols) (this.x = 0), this.down();
				const row = this.rows[this.y];
				while (row.length < this.x) row.push([' ', GREY]);
				row[this.x++] = [t, this.sgr];
			}
		}
	}
	down() {
		this.rows[++this.y] ??= [];
		if (this.rows.length > this.count) this.rows.shift(), this.y--;
	}
	get text() {
		return Array.from({ length: this.count }, (_, i) => rowOf(this.rows[i] ?? []));
	}
}

const pad = (rows) => rows.map((r) => r.map((c, i) => (i < r.length - 1 ? c.padEnd(Math.max(...rows.map((o) => (o[i] ?? '').length)) + 1) : c)).join(' ')).join('\n');

const commands = {
	help: () => 'This is a demo. It knows: ' + Object.keys(commands).filter((c) => !['ll', 'halt', 'poweroff', 'fastfetch'].includes(c)).join(', ') + '.',
	ls: ({ args }) => (args.some((a) => a.startsWith('/')) ? 'bin  boot  dev  etc  home  lib  mnt  proc  root  run  sys  tmp  usr  var' : 'demo.txt'),
	ll: () => pad([['-rw-r--r--', '1', 'root', 'root', '34', 'Dec 24 18:00', 'demo.txt']]),
	cat: ({ args, os }) =>
		({ 'demo.txt': 'Nothing here is real. Have fun!', '/etc/os-release': `PRETTY_NAME="${os}"\nNAME="${os.replace(/ [\d.]+$/, '')}"`, '/etc/hostname': 'demo' })[args[0]] ?? `cat: ${args[0] ?? '-'}: No such file or directory`,
	pwd: ({ user }) => (user === 'root' ? '/root' : `/home/${user}`),
	whoami: ({ user }) => user,
	hostname: ({ host }) => host,
	uname: ({ args, host }) => (args[0] === '-a' ? `Linux ${host} 7.1.4 #1 SMP PREEMPT_DYNAMIC x86_64 GNU/Linux` : 'Linux'),
	uptime: ({ since }) => ` ${new Date().toTimeString().slice(0, 8)} up ${Math.floor((Date.now() - since) / 60_000)} min,  1 user,  load average: 0.08, 0.03, 0.01`,
	date: () => new Date().toString().replace(/ \(.*/, ''),
	ip: ({ ip, mac }) => `1: lo: <LOOPBACK,UP,LOWER_UP> mtu 65536\n    inet 127.0.0.1/8 scope host lo\n2: eth0: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500\n    link/ether ${mac}\n    inet ${ip}/24 scope global eth0`,
	lsblk: () => pad([['NAME', 'SIZE', 'TYPE', 'MODEL'], ['sda', '465.8G', 'disk', 'Demo SSD 500GB'], ['├─sda1', '512M', 'part', ''], ['└─sda2', '465.3G', 'part', '']]),
	df: () => pad([['Filesystem', 'Size', 'Used', 'Avail', 'Use%', 'Mounted on'], ['tmpfs', '7.8G', '1.1G', '6.7G', '15%', '/']]),
	free: () => pad([['', 'total', 'used', 'free'], ['Mem:', '15.6Gi', '1.9Gi', '13.7Gi'], ['Swap:', '0B', '0B', '0B']]),
	echo: ({ args }) => args.join(' '),
	clear: () => '\x1b[H\x1b[2J',
	reboot: ({ reboot }) => (reboot(), 'The machine reboots.'),
	exit: ({ exit }) => (exit(), 'logout')
};

// me: { user, host, os, ip, mac, reboot, exit }, prompt: as it is shown, write gets what the shell says
export class Shell {
	line = '';
	past = [];
	at = 0;
	constructor(me, prompt, write) {
		Object.assign(this, { me: { since: Date.now(), ...me }, prompt, write });
	}
	start(greeting = '') {
		this.write((greeting && greeting.replaceAll('\n', '\r\n') + '\r\n') + this.prompt);
	}
	key(text) {
		for (const [t] of text.matchAll(/\x1b\[?\[?[\d;]*[A-Za-z~]|\x1b|[^]/gu)) {
			if (t === '\x1b[A' || t === '\x1b[B') {
				this.at = Math.min(this.past.length, Math.max(0, this.at + (t === '\x1b[A' ? -1 : 1)));
				this.write('\b \b'.repeat(this.line.length) + (this.line = this.past[this.at] ?? ''));
			} else if (t === '\x7f' || t === '\b') {
				if (this.line) (this.line = this.line.slice(0, -1)), this.write('\b \b');
			} else if (t === '\x03') (this.line = ''), this.write('^C\r\n' + this.prompt);
			else if (t === '\x0c') this.write('\x1b[H\x1b[2J' + this.prompt + this.line);
			else if (t === '\r') this.enter();
			else if (t >= ' ' && t !== '\x7f' && t[0] !== '\x1b') (this.line += t), this.write(t);
		}
	}
	enter() {
		const line = this.line.trim(), [name, ...args] = line.split(/\s+/);
		this.line = '';
		if (line) this.at = this.past.push(line);
		let gone = false;
		const run = Object.hasOwn(commands, name) && commands[name];
		const says = !line ? '' : run ? run({ ...this.me, args, exit: () => (gone = true) }) : `${name}: not in this demo, try help`;
		this.write('\r\n' + (says && says.replaceAll('\n', '\r\n') + (says.endsWith('J') ? '' : '\r\n')) + (gone ? '' : this.prompt));
		if (gone) this.me.exit?.();
	}
}
