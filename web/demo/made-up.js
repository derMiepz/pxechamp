// Who and what is in the demo. Nobody has these: the MACs and addresses are those for examples (RFC 7042, RFC 5737).
const at = (minutes) => new Date(Date.now() - minutes * 60_000).toISOString();

// the images that are on at first: their size, how old they are, and a version that is not the newest one
export const images = {
	'quick-install': { size: 1.87e9, days: 2 },
	'debian-trixie': { size: 54e6, days: 9 },
	fedora: { size: 1.1e9, days: 30, set: { version: '', size: 0, installed_at: null, checked_at: null } },
	mint: { size: 3.3e9, days: 16 },
	archlinux: { size: 1.4e9, days: 24 },
	alpine: { size: 224e6, days: 40, version: '3.25.0' },
	'ubuntu-server-26.04': { size: 2.9e9, days: 12 },
	systemrescue: { size: 1.2e9, days: 5 },
	hwinfo: { size: 60e6, days: 2 },
	hwtest: { size: 1.2e9, days: 5 },
	clonezilla: { size: 480e6, days: 21, set: { status: 'failed', error: 'download: the connection was closed after 212 MiB of 480 MiB' } },
	memtest: { size: 1.1e6, days: 60 },
	freedos: { size: 317e6, days: 5 },
	'windows-11-pro': { size: 6.9e9, days: 12 },
	netinfo: {}, local: {}, 'uefi-shell': {}
};

// what is off at first and much smaller than the others
export const sizes = { tinycore: 22e6 };

// ISOs of somebody's own, their names and sizes: one starts, one perhaps, one can not
export const isos = [['lubuntu-26.04-desktop-amd64.iso', 3.4e9, 'Lubuntu 26.04 LTS'], ['FD14LIVE.iso', 316e6, 'FreeDOS 1.4'], ['ghostbsd-26.1-amd64.iso', 2.9e9, 'GhostBSD 26.1']];
export const isoID = (file, name) => `iso-${name.toLowerCase().replace(/[^a-z0-9]+/g, '-')}-${file.length.toString(16).padStart(4, '0')}`;

// for the UEFI Shell
export const shellFiles = [['AfuEfix64.efi', 655e3], ['E7D25AMS.1K0', 33.6e6], ['startup.nsh', 62]].map(([name, size]) => ({ name, size, problem: '', folder: false }));

// and for FreeDOS
export const dosFiles = [['AFUDOS.EXE', 178e3], ['bios-update-1.23.rom', 16.8e6, 'BIOS-U~1.ROM']].map(([name, size, dos]) => ({ name, size, dos, problem: '', folder: false }));

// for Windows
const driver = (file, name, cls, provider, version, date, windows = '', problem = '') => ({ file, name, devices: 1, class: cls, provider, version, date, windows, problem });
export const driverPacks = [
	{ name: 'e2f68', size: 1.4e6, loads: 1.4e6, own: false, archive: false, found: 0, problem: '', drivers: [{ ...driver('e2f68.inf', 'Demo Ethernet Controller (3) I226-V', 'Net', 'Demo', '2.1.5.7', '2026-03-12', 'Windows 11 24H2'), devices: 8 }] },
	{ name: 'rtl8127_1127.9', size: 1.1e6, loads: 1.1e6, own: true, archive: false, found: 0, problem: '', drivers: [driver('rt25cx21x64.inf', 'Realtek Gaming 10GbE Family Controller', 'Net', 'Realtek', '1127.9', '2026-06-02', 'Windows 11 24H2')] },
	{ name: 'netkvm_100.104.104.29500', size: 0.9e6, loads: 0.9e6, own: true, archive: false, found: 0, problem: '', drivers: [driver('netkvm.inf', 'Red Hat VirtIO Ethernet Adapter', 'Net', 'Red Hat', '100.104.104.29500', '2026-05-19', 'Windows 11 24H2')] },
	{ name: 'netkvm-old_100.95.104.26200', size: 0.9e6, loads: 0.9e6, own: true, archive: false, found: 0, problem: '', drivers: [driver('netkvm.inf', 'Red Hat VirtIO Ethernet Adapter', 'Net', 'Red Hat', '100.95.104.26200', '2026-05-19', 'Windows 10 1607')] },
	{ name: 'vioscsi_100.104.104.29500', size: 0.3e6, loads: 0.3e6, own: true, archive: false, found: 0, problem: '', drivers: [driver('vioscsi.inf', 'Red Hat VirtIO SCSI pass-through controller', 'SCSIAdapter', 'Red Hat', '100.104.104.29500', '2026-05-19', 'Windows 11 24H2')] },
	{ name: 'vioscsi-old_100.95.104.26200', size: 0.3e6, loads: 0.3e6, own: true, archive: false, found: 0, problem: '', drivers: [driver('vioscsi.inf', 'Red Hat VirtIO SCSI pass-through controller', 'SCSIAdapter', 'Red Hat', '100.95.104.26200', '2026-05-19', 'Windows 10 1607')] },
	{ name: 'viostor_100.104.104.29500', size: 0.3e6, loads: 0.3e6, own: true, archive: false, found: 0, problem: '', drivers: [driver('viostor.inf', 'Red Hat VirtIO SCSI controller', 'SCSIAdapter', 'Red Hat', '100.104.104.29500', '2026-05-19', 'Windows 11 24H2')] },
	{ name: 'viostor-old_100.95.104.26200', size: 0.3e6, loads: 0.3e6, own: true, archive: false, found: 0, problem: '', drivers: [driver('viostor.inf', 'Red Hat VirtIO SCSI controller', 'SCSIAdapter', 'Red Hat', '100.95.104.26200', '2026-05-19', 'Windows 10 1607')] }
];

export const keymaps = ['be', 'br', 'ch', 'cz', 'de', 'dk', 'es', 'fi', 'fr', 'gb', 'hr', 'hu', 'it', 'latam', 'nl', 'no', 'pl', 'pt', 'ro', 'se', 'si', 'sk', 'tr', 'us'];

export const keys = [{ line: 'ssh-ed25519 AAAADEMO alex@laptop', type: 'ssh-ed25519', name: 'alex@laptop', fingerprint: 'SHA256:DemoDemoDemoDemoDemoDemoDemoDemoDemoDemo001' }];

export const scripts = [
	{ id: 'updates', name: 'Install updates', type: 'cloud-init', text: '#cloud-config\npackage_update: true\npackage_upgrade: true\n', always: true },
	{ id: 'htop', name: 'htop and tmux', type: 'script', text: '#!/bin/sh\napt-get update\napt-get install -y htop tmux\n', always: false }
];

const nvme = { health: 'ok', name: 'nvme0n1', model: 'Demo SSD 1TB', values: '41 °C, 3 % used, 8120 h' };
const old = { health: 'warn', name: 'sda', model: 'Demo HDD 4TB', values: '36 °C, 12 bad sectors, 31044 h' };

// the disks of a machine, the bus last as Linux tells it
const disk = (gb, model, serial, ...has) => ({ size: gb * 1e9, model, serial, has });
const mswin = ['105 MB EFI system partition', '17 MB Microsoft reserved partition', '511 GB Basic data partition'];

// what Add machine finds, gone: so many minutes ago
export const devices = [
	{ mac: '00:00:5e:00:53:21', hostname: 'gaming-pc', ip: '192.0.2.41', maker: 'ASUS', kind: 'windows' },
	{ mac: '00:00:5e:00:53:23', hostname: '', ip: '192.0.2.43', maker: 'Intel' },
	{ mac: '00:00:5e:00:53:22', hostname: 'printer', ip: '192.0.2.42', maker: 'Brother' },
	{ mac: '00:00:5e:00:53:24', hostname: 'tv', ip: '192.0.2.44', maker: 'Samsung', gone: 180 },
	{ mac: '02:00:5e:00:53:25', hostname: '', ip: '192.0.2.45', maker: '', kind: 'random' },
	{ mac: '00:00:5e:00:53:01', hostname: 'router', ip: '192.0.2.1', maker: 'AVM', kind: 'router' }
];

// add makes a machine that is off; below it does what it did last
export function fillMachines(s, add) {
	const mac = (n) => `00:00:5e:00:53:${n}`, last = (label, minutes, result = '', reason = '') => ({ label, at: at(minutes), result, reason });
	const logged = (m, minutes, ...lines) => {
		m.log = lines.map(([source, text, bad = false], i) => ({ at: at(minutes - i / 20), source, text, bad }));
		m.last_seen = at(minutes);
	};
	const start = [['DHCP', 'UEFI firmware asked for a boot file: snponly-signed-shim.efi'], ['TFTP', 'snponly-signed-shim.efi sent, 1.0 MiB in 180ms'], ['DHCP', 'iPXE asked for a boot file: boot.ipxe'], ['MENU', 'Menu loaded']];
	const before = (m, label, minutes, result, reason, ...lines) => {
		const log = [...start, ['MENU', 'Menu choice: ' + label], ...lines].map(([source, text, bad = false], i) => ({ at: at(minutes - i / 20), source, text, bad }));
		return { ...last(label, minutes, result, reason), log: m.addLog(log) };
	};
	const running = (m, id, minutes, test) => {
		const t = s.target(id);
		m.last = last(t.label, minutes, 'loaded');
		logged(m, minutes, ...start, ['MENU', 'Menu choice: ' + t.label], ['HTTP', 'vmlinuz sent, 15.5 MiB in 1s'], ['HTTP', 'initrd.img sent, 78.0 MiB in 6s'], ['LINUX', 'Screen of Linux connected']);
		m.runs(t.entry, t.variant, test);
	};

	// starts while somebody looks, and somebody there picks Debian
	const fresh = add({ mac: mac('10'), ip: '192.0.2.31', model: 'Dell OptiPlex 7090', maker: 'Dell', serial: 'DEMO010', known: 0, drives: [disk(256, 'Demo SSD 256GB nvme', 'DEMO1001')] });
	fresh.boot(3000);
	const visitor = setInterval(() => {
		const menu = fresh.view?.items && fresh.view;
		if (!menu) return;
		if (menu.used || menu.left > 22) return menu.used && clearInterval(visitor);
		clearInterval(visitor);
		const to = menu.items.findIndex((i) => i.entry?.id === 'debian-trixie');
		const go = setInterval(() => {
			if (fresh.view !== menu || (menu.used && menu.at !== step)) return clearInterval(go);
			if (step === to) return clearInterval(go), menu.key('\r');
			menu.key('\x1b[B');
			step++;
		}, 450);
		let step = 0;
	}, 500);

	const desk = add({ mac: mac('11'), ip: '192.0.2.32', hostname: 'mint', model: 'Lenovo ThinkPad T14', maker: 'Lenovo', serial: 'DEMO011', drives: [disk(1000, 'Demo SSD 1TB nvme', 'DEMO1101', 'nvme0n1p1 512M vfat', 'nvme0n1p2 931G ext4 root')] });
	running(desk, 'mint', 6, true);

	const quick = add({ mac: mac('12'), ip: '192.0.2.33', model: 'HP EliteDesk 800 G6', maker: 'HP', serial: 'DEMO012' });
	quick.install = { state: 'starting', percent: 0, began: Date.now() };
	running(quick, 'quick-install', 2);

	const menu = add({ mac: mac('13'), ip: '192.0.2.34', hostname: 'lab-1', model: 'Lenovo ThinkCentre M720q', maker: 'Lenovo', serial: 'DEMO013', drives: [disk(512, 'Demo SSD 512GB nvme', 'DEMO1301', ...mswin)] });
	logged(menu, 1, ...start);
	menu.splash = 'Midnight';
	menu.last = last('Boot from local disk', 7 * 60);
	menu.menu(0);

	const nas = add({ mac: mac('14'), ip: '192.0.2.20', hostname: 'nas', model: 'HPE ProLiant MicroServer Gen10 Plus', maker: 'HPE', serial: 'DEMO014', drives: [disk(4000, 'Demo HDD 4TB sata', 'DEMO1401', 'sda1 3.6T ext4 data'), disk(1000, 'Demo SSD 1TB nvme', 'DEMO1402', 'nvme0n1p1 512M vfat', 'nvme0n1p2 931G ext4 root')], disks: [old, nvme] });
	const rescue = s.target('systemrescue').label;
	nas.boots = [last('Boot from local disk', 1500), before(nas, rescue, 2 * 1440, 'loaded', '', ['HTTP', 'vmlinuz sent, 15.5 MiB in 1s'], ['HTTP', 'sysresccd.img sent, 61.0 MiB in 5s'], ['LINUX', 'Screen of Linux connected']),
		before(nas, rescue, 2 * 1440 + 9, 'broken', 'sysresccd.img: 12.4 MiB of 61.0 MiB', ['HTTP', 'vmlinuz sent, 15.5 MiB in 1s'], ['HTTP', 'sysresccd.img stopped at 12.4 MiB of 61.0 MiB', true]),
		before(nas, s.target('quick-install').label, 4 * 1440, 'installed', '', ['HTTP', 'linux sent, 11.8 MiB in 1s'], ['HTTP', 'initrd.img sent, 21.4 MiB in 2s'])];
	nas.installed = { system: 'Debian 13', hostname: 'nas', at: at(4 * 1440), scripts: { state: 'failed', failed: ['htop and tmux'] } };
	const output = [['ERROR', "('scripts_user', RuntimeError('Runparts: 1 failures (part-001) in 1 attempted commands'))", true], ['OUTPUT', 'Reading package lists...'], ['OUTPUT', 'E: Unable to locate package htop']];
	nas.boots.splice(3, 0, { label: 'First start of Debian 13', at: at(4 * 1440 - 1), result: 'scripts', reason: '', log: nas.addLog(output.map(([source, text, bad = false]) => ({ at: at(4 * 1440 - 1), source, text, bad }))) });
	running(nas, 'hwtest/8-h', 165, { minutes: 480, seconds: 9900, temp: 71, hottest: 74, failures: [], warnings: ['The disk has bad sectors, so back it up: sda.'], disks: nas.disks });

	const broken = add({ mac: mac('15'), ip: '192.0.2.35', arch: 'bios', hostname: 'old-thinkpad', model: 'Lenovo ThinkPad T430', maker: 'Lenovo', serial: 'DEMO015', known: 0, drives: [disk(320, 'Demo HDD 320GB sata', 'DEMO1501', 'sda1 298G ntfs')] });
	Object.assign(broken, { name: 'Laptop in the attic', notes: 'Battery is dead' });
	const clonezilla = s.target('clonezilla').label;
	broken.last = last(clonezilla, 190, 'broken', 'initrd.img: 12.4 MiB of 78.0 MiB');
	logged(broken, 190, ['DHCP', 'BIOS firmware asked for a boot file: undionly.kpxe'], ['TFTP', 'undionly.kpxe sent, 92 KiB in 90ms'], ...start.slice(2), ['MENU', 'Menu choice: ' + clonezilla], ['HTTP', 'vmlinuz sent, 11.6 MiB in 400ms'], ['HTTP', 'initrd.img stopped at 12.4 MiB of 78.0 MiB', true]);

	const office = add({ mac: mac('16'), ip: '192.0.2.36', hostname: 'office-pc', model: 'Dell OptiPlex 7050', maker: 'Dell', serial: 'DEMO016', drives: [disk(4000, 'Demo HDD 4TB sata', 'DEMO1601', 'sda1 3.6T ntfs')] });
	const tested = (minutes, state, hottest, sectors, failures = []) => ({ state, at: at(minutes), silent: false, minutes: 20, seconds: 1200, temp: hottest - 6, hottest, failures,
		warnings: sectors ? ['The disk has bad sectors, so back it up: sda.'] : [], disks: [{ ...old, health: sectors ? 'warn' : 'ok', values: `35 °C, ${sectors} bad sectors, ${31044 - Math.floor(minutes / 60)} h` }] });
	office.disks = [old];
	office.readHardware();
	office.hardware.at = at(570);
	office.hwtest = tested(570, 'warnings', 83, 12);
	office.hwtests = [tested(12 * 1440, 'failed', 74, 4, ['The test found 3 errors: wrong data from the RAM or the CPU.']), tested(90 * 1440, 'passed', 71, 0)];
	office.last = last('Boot from local disk', 540);
	logged(office, 540, ...start, ['MENU', 'Menu choice: Boot from local disk']);

	const attic = add({ mac: mac('17'), ip: '192.0.2.37', hostname: 'workshop', model: 'Fujitsu Esprimo Q558', maker: 'Fujitsu', serial: 'DEMO017', drives: [disk(500, 'Demo SSD 500GB sata', 'DEMO1701', 'sda1 512M vfat', 'sda2 465G ext4 root'), disk(2000, 'Demo HDD 2TB sata', 'DEMO1702', 'sdb1 1.8T ext4 home')] });
	attic.last = last(s.target('start-system').label, 1);
	logged(attic, 1, ...start, ['MENU', 'Menu choice: ' + attic.last.label]);
	attic.asks(['Debian GNU/Linux 12 (bookworm) (hd0,gpt2)', 'Linux Mint 22.3 (hd1,msdos1)', 'Windows (hd0,gpt1)']);

	// an image comes while somebody looks
	setTimeout(() => s.update(['fedora']), 2500);
}

// the log of the server
export function serverLog() {
	const line = (minutes, level, text) => `time=${at(minutes)} level=${level} msg=${text}\n`;
	return line(9 * 1440, 'INFO', 'pxechamp version=demo') + line(9 * 1440, 'INFO', 'starting interface=eth0 ip=192.0.2.2') + line(1200, 'WARN', '"no signature" of=clonezilla') +
		line(1190, 'ERROR', 'update image=clonezilla err="download: the connection was closed after 212 MiB of 480 MiB"') + line(2, 'INFO', '"next boot" mac=00:00:5e:00:53:12 image=quick-install');
}

// what a Linux has said since its start
export function messages(m) {
	if (!m.awaits?.here) return '';
	const lines = ['Linux version 7.1.4 (build@demo) #1 SMP PREEMPT_DYNAMIC', 'Command line: quiet splash', 'x86/fpu: Supporting XSAVE feature 0x001: x87 floating point registers', `DMI: ${m.model}`, 'tsc: Detected 2900.000 MHz processor', 'smp: Brought up 1 node, 8 CPUs', 'Memory: 16012480K/16384000K available',
		'pci 0000:00:1f.6: [8086:15bb] type 00 class 0x020000', 'nvme nvme0: 8/0/0 default/read/poll queues', 'e1000e 0000:00:1f.6 eth0: (PCI Express:2.5GT/s:Width x1) ' + m.mac, 'e1000e 0000:00:1f.6 eth0: NIC Link is Up 1000 Mbps Full Duplex', 'systemd[1]: Detected architecture x86-64.', 'systemd[1]: Reached target network.target - Network.', 'systemd[1]: Started getty@tty1.service - Getty on tty1.', 'This is a demo: nothing here is real.'];
	return lines.map((l, i) => `[${(i * 0.731 + 0.004).toFixed(6).padStart(12)}] ${l}`).join('\n') + '\n';
}
