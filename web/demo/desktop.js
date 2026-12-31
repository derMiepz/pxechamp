// The desktop of Linux Mint: pictures of a few states, recorded in a virtual machine. A click leads from one to the
// next, the pointer and what is typed in the terminal are drawn here. It goes out as tiles, as from a machine.
import { GREEN, GREY, Shell, Term, paint } from './shell.js';

export const W = 1280, H = 800;
const TILE = 64;
const files = import.meta.glob('./recorded/*.webp', { eager: true, query: '?url', import: 'default' });
const loaded = {};
const load = (name) => (loaded[name] ??= fetch(files[`./recorded/${name}.webp`]).then((r) => r.blob()).then((b) => createImageBitmap(b)));

// where a click leads: x, y, right, bottom, the next state; the first that fits. Below it: the desktop itself
const desktop = [[0, 760, 48, 800, 'menu'], [60, 760, 100, 800, 'files'], [148, 760, 188, 800, 'terminal'], [60, 35, 180, 110, 'installer']];
const places = {
	desktop,
	menu: [[18, 392, 160, 448, 'files'], [0, 335, 665, 759, 'menu'], [0, 760, 48, 800, 'desktop'], ...desktop, [0, 0, W, H, 'desktop']],
	files: [[1010, 92, 1036, 118, 'desktop'], [240, 89, 1040, 671, 'files'], ...desktop],
	terminal: [[995, 122, 1021, 148, 'desktop'], [249, 115, 1031, 645, 'terminal'], ...desktop],
	installer: [[993, 44, 1019, 70, 'desktop'], [491, 529, 787, 575, 'language'], [256, 34, 1023, 729, 'installer'], ...desktop],
	language: [[993, 44, 1019, 70, 'desktop'], [837, 685, 922, 719, 'desktop'], [256, 34, 1023, 729, 'language'], ...desktop]
};

const letters = { 2: '1!', 3: '2@', 4: '3#', 5: '4$', 6: '5%', 7: '6^', 8: '7&', 9: '8*', 10: '9(', 11: '0)', 12: '-_', 13: '=+', 26: '[{', 27: ']}', 39: ';:', 40: "'\"", 41: '`~', 43: '\\|', 51: ',<', 52: '.>', 53: '/?', 57: '  ' };
['qwertyuiop', 'asdfghjkl', 'zxcvbnm'].forEach((row, i) => [...row].forEach((c, n) => (letters[[16, 30, 44][i] + n] = c + c.toUpperCase())));
const others = { 14: '\x7f', 28: '\r', 96: '\r', 103: '\x1b[A', 108: '\x1b[B' };

export class Desktop {
	state = 'desktop';
	pointer = null;
	down = new Set();
	pix = new Uint32Array(W * H);
	constructor(me, changed) {
		this.canvas = Object.assign(document.createElement('canvas'), { width: W, height: H });
		this.changed = changed;
		this.me = { ...me, user: 'mint', host: 'mint' };
		this.open();
	}
	open() {
		this.term = new Term(96, 28);
		this.shell = new Shell({ ...this.me, exit: () => this.go('desktop') }, paint(GREEN, 'mint@mint') + ':' + paint('0;38;2;114;159;207', '~') + '$ ', (t) => this.term.feed(t));
		this.shell.start();
	}
	go(state) {
		if (state === 'terminal' && this.state !== state) this.open();
		this.state = state;
		this.draw();
	}
	async draw() {
		if (this.drawing) return (this.again = true);
		this.drawing = true;
		const { state } = this, image = await load(state);
		const ctx = this.canvas.getContext('2d', { willReadFrequently: true });
		ctx.drawImage(image, 0, 0);
		if (state === 'terminal') this.type(ctx);
		if (this.pointer) arrow(ctx, ...this.pointer);
		this.pix = new Uint32Array(ctx.getImageData(0, 0, W, H).data.buffer);
		this.drawing = false;
		this.changed();
		if (this.again) (this.again = false), this.draw();
	}
	type(ctx) {
		ctx.fillStyle = '#2b2a2d';
		ctx.fillRect(254, 160, 770, 476);
		ctx.textBaseline = 'top';
		this.term.rows.forEach((row, y) =>
			row.forEach(([c, sgr], x) => {
				ctx.font = `${/;1;/.test(sgr) ? 700 : 400} 13.3px 'Console Mono', 'DejaVu Sans Mono', monospace`;
				ctx.fillStyle = sgr === GREY ? '#e6e6e6' : `rgb(${sgr.match(/38;2;(\d+;\d+;\d+)/)?.[1].replaceAll(';', ',') ?? '230,230,230'})`;
				if (c !== ' ') ctx.fillText(c, 256 + x * 8, 163 + y * 17);
			})
		);
		ctx.fillStyle = '#e6e6e6';
		ctx.fillRect(256 + this.term.x * 8, 162 + this.term.y * 17, 8, 16);
	}
	// what the page sends (Picture.svelte): 5 bytes for each move, button, key or turn of the wheel
	input(b) {
		for (let i = 0; i + 4 < b.length; i += 5) {
			const kind = String.fromCharCode(b[i]), a = b[i + 1] | (b[i + 2] << 8), v = b[i + 3] | (b[i + 4] << 8);
			if (kind === 'p') (this.pointer = [Math.round((a / 65535) * (W - 1)), Math.round((v / 65535) * (H - 1))]), this.draw();
			else if (kind === 'b' && a === 0 && v && this.pointer) {
				const [x, y] = this.pointer, to = places[this.state].find(([l, t, r, u]) => x >= l && x < r && y >= t && y < u)?.[4];
				if (to) this.go(to);
			} else if (kind === 'k') this.key(a, v);
		}
	}
	key(code, on) {
		on ? this.down.add(code) : this.down.delete(code);
		if (!on) return;
		if (code === 125) this.go(this.state === 'menu' ? 'desktop' : 'menu');
		else if ((code === 1 && this.state === 'menu') || (code === 62 && this.down.has(56))) this.go('desktop');
		else if (code === 28 && this.state === 'installer') this.go('language');
		else if (this.state === 'terminal') {
			const shift = this.down.has(42) || this.down.has(54);
			this.shell.key(this.down.has(29) ? { 46: '\x03', 38: '\x0c' }[code] ?? '' : others[code] ?? letters[code]?.[+shift] ?? '');
			this.draw();
		}
	}
	tiles(seen) {
		return tilesOf(this.pix, seen);
	}
}

// the message with the tiles of pix that differ from what somebody has seen, null: there are none
export function tilesOf(pix, seen) {
	const out = [W & 255, W >> 8, H & 255, H >> 8], across = W / TILE;
	for (let n = 0; n < across * Math.ceil(H / TILE); n++) {
		const x = (n % across) * TILE, y = Math.floor(n / across) * TILE, high = Math.min(TILE, H - y);
		if (seen && same(pix, seen, x, y, high)) continue;
		out.push(n & 255, n >> 8, 1);
		pack(pix, x, y, high, out);
	}
	return out.length > 4 ? new Uint8Array(out) : null;
}

function same(a, b, x, y, high) {
	for (let l = y; l < y + high; l++) for (let i = l * W + x, end = i + TILE; i < end; i++) if (a[i] !== b[i]) return false;
	return true;
}

// one tile in the form that unpack() of src/lib/tiles.js reads: runs of the last color, of the line above, a color seen before, a new one
function pack(pix, x, y, high, out) {
	const seen = new Int32Array(64).fill(-16777216), all = TILE * high, at = (i) => (y + (i >> 6)) * W + x + (i & 63);
	const run = (kind, most, n) => (n > most ? out.push(kind | most, n & 255, n >> 8) : out.push(kind | (n - 1)));
	let last = 0xff000000;
	for (let i = 0; i < all; ) {
		let left = 0, up = 0;
		while (i + left < all && pix[at(i + left)] === last) left++;
		if (i >= TILE) while (i + up < all && pix[at(i + up)] === pix[at(i + up) - W]) up++;
		if (up > left) run(0, 31, up), (i += up), (last = pix[at(i - 1)]);
		else if (left) run(0x40, 63, left), (i += left);
		else {
			last = pix[at(i++)];
			const r = last & 255, g = (last >> 8) & 255, b = (last >> 16) & 255, place = Math.imul((r << 16) | (g << 8) | b, 0x9e3779b1) >>> 26;
			if (seen[place] === (last | 0)) out.push(0x80 | place);
			else out.push(0xea, r, g, b);
			seen[place] = last;
		}
	}
}

function arrow(ctx, x, y) {
	ctx.beginPath();
	for (const [dx, dy] of [[0, 0], [0, 17], [4, 13], [7, 20], [10, 19], [7, 12], [12, 12]]) ctx.lineTo(x + dx, y + dy);
	ctx.closePath();
	ctx.fillStyle = '#111';
	ctx.fill();
	ctx.strokeStyle = '#fff';
	ctx.stroke();
}
