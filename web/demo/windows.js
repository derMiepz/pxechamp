// Windows Unattended in the demo: a window drawn here, with how far it is. Nothing of it is from Microsoft.
import { W, H, tilesOf } from './desktop.js';

const GOLD = '#e8b020', TEXT = '#f4efe4', GREY = '#a59d8c', FONT = "'DejaVu Sans', Verdana, sans-serif";

export class WindowsSetup {
	windows = true; // for main.js and machine.js
	pix = new Uint32Array(W * H);
	constructor(m, entry, changed) {
		Object.assign(this, { m, entry, changed });
		this.canvas = Object.assign(document.createElement('canvas'), { width: W, height: H });
	}
	start(unattended) {
		this.unattended = unattended;
		if (unattended) this.timer = setTimeout(() => this.m.offerInstall(), 1500);
	}
	end() {
		clearTimeout(this.timer);
	}
	key() {
		if (this.m.install?.state === 'auto') this.m.cancel();
	}
	// see Desktop.input
	input(b) {
		for (let i = 0; i + 4 < b.length; i += 5) if (b[i] === 107 && b[i + 3]) this.key();
	}
	// title, a line below it, and the percent of the bar
	words() {
		const i = this.m.install, system = i?.offer?.systems.find((s) => s.id === i.answers?.image)?.label ?? this.entry.name;
		if (!this.unattended) return [this.entry.name, 'Its setup runs here on a real machine. The demo plays Unattended: pick it as next boot.'];
		if (i?.state === 'waiting') return ['Waiting for your answers', 'They are on the page of this machine, under Unattended.'];
		if (i?.state === 'auto') {
			const { system, disk, answers } = i.plan, left = this.m.left();
			return [system, `Erases ${answers.disk}, ${disk} in ${left} s.`, undefined, left];
		}
		if (['answered', 'started', 'writing'].includes(i?.state)) return [`Installing ${system}`, i.percent ? `${i.percent} %` : 'Starting', i.percent];
		return [this.entry.name, 'Starting'];
	}
	show() {
		const words = this.words(), now = words.join('\n');
		if (now !== this.drawn) (this.drawn = now), this.draw(...words);
		return { cols: 0, rows: [], x: 0, y: 0, linux: { tty: 1, graphics: true, windows: true } };
	}
	tiles(seen) {
		return tilesOf(this.pix, seen);
	}
	// left: the seconds until it erases the disk
	draw(title, line, percent, left) {
		const c = this.canvas.getContext('2d', { willReadFrequently: true }), x = 240, y = 220, w = 800, h = 360;
		const box = (color, ...at) => ((c.fillStyle = color), c.beginPath(), c.roundRect(...at), c.fill());
		const say = (text, size, color, tx, ty, weight = 400) => ((c.font = `${weight} ${size}px ${FONT}`), (c.fillStyle = color), c.fillText(text, tx, ty, w - 80));
		c.textBaseline = 'middle';
		box('#17130c', 0, 0, W, H, 0);
		c.textAlign = 'center';
		say('Demo', 90, '#8a6c1d', W / 2, 120, 700);
		c.textAlign = 'left';
		box('#4a3d1d', x - 1, y - 1, w + 2, h + 2, 11);
		box('#241e13', x, y, w, h, 10);
		box('#332a19', x, y, w, 46, [10, 10, 0, 0]);
		say('PXEChamp demo', 17, GREY, x + 20, y + 24);
		say(title, 32, TEXT, x + 40, y + 125, 700);
		say(line, 18, GREY, x + 40, y + 180);
		if (left !== undefined) say(String(left), 110, GOLD, x + 40, y + 280, 700), say('Press any key to cancel.', 24, TEXT, x + 220, y + 280);
		if (percent !== undefined) {
			box('#3d331e', x + 40, y + 235, w - 80, 18, 9);
			if (percent) box(GOLD, x + 40, y + 235, Math.max(18, ((w - 80) * percent) / 100), 18, 9);
		}
		this.pix = new Uint32Array(c.getImageData(0, 0, W, H).data.buffer);
	}
}
