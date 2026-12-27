// xterm.js for the console (Console.svelte) and the text screen (TextScreen.svelte). Large, so only these load it.
import { FitAddon } from '@xterm/addon-fit';
import { Terminal } from '@xterm/xterm';
import '@xterm/xterm/css/xterm.css';
import './terminal.css';

// xterm.js measures the font when it opens
await Promise.allSettled([document.fonts.load("600 16px 'Menu Mono'"), document.fonts.load("600 16px 'Screen Mono'", 'a─'), ...[500, 600, 700].map((weight) => document.fonts.load(`${weight} 16px 'Console Mono'`, 'aā─'))]);

// from the colors of the theme; what can not be read on another, xterm.js corrects (minimumContrastRatio)
const plain = { red: 'var(--destructive)', green: 'var(--success)', yellow: 'var(--warning)', blue: 'var(--code-name)', magenta: 'var(--code-keyword)',
	cyan: 'color-mix(in oklab, var(--success), var(--code-name))' };
const colors = {
	...plain,
	...Object.fromEntries(Object.entries(plain).map(([k, v]) => ['bright' + k[0].toUpperCase() + k.slice(1), `color-mix(in oklab, ${v} 70%, var(--foreground))`])),
	black: 'oklch(0.2 0 0)', brightBlack: 'var(--muted-foreground)', white: 'oklch(0.87 0 0)', brightWhite: 'oklch(0.985 0 0)',
	background: 'var(--popover)', foreground: 'var(--popover-foreground)', cursor: 'var(--primary)', cursorAccent: 'var(--primary-foreground)',
	selectionBackground: 'color-mix(in oklab, var(--primary) 35%, var(--popover))'
};
function theme(parent) {
	const probe = parent.appendChild(document.createElement('span'));
	const found = Object.entries(colors).map(([k, v]) => [k, ((probe.style.color = v), getComputedStyle(probe).color)]);
	probe.remove();
	return Object.fromEntries(found);
}

// leaves: the keys that the browser gets, to go on to the next element
function open(parent, options, leaves) {
	const term = new Terminal({ fontFamily: `'Console Mono', ${getComputedStyle(parent).fontFamily}`, ...options });
	term.open(parent);
	term.attachCustomKeyEventHandler((ev) => {
		if (leaves(ev)) return false;
		if (!ev.ctrlKey || ev.code !== 'KeyC' || !(ev.shiftKey || term.hasSelection())) return true;
		ev.preventDefault(); // Ctrl+Shift+C opens the tools of the browser
		if (ev.type === 'keydown' && term.hasSelection()) document.execCommand('copy'), term.clearSelection(); // works without https
		return false;
	});
	return term;
}

// The text screen of a machine. show() gets all of it as the server sends it, with what the page makes of its size.
export function createScreen(parent, { onkeys, leaves }) {
	// bold is only a lighter color, as on a monitor
	const theme = { background: '#0000', foreground: '#aaa', cursor: '#aaa', cursorAccent: '#000' };
	const term = open(parent, { theme, allowTransparency: true, cursorInactiveStyle: 'block', fontWeight: 600, fontWeightBold: 600 }, leaves);
	term.write('\x1b[?1049h'); // the screen without lines to scroll back, only that has a cursor before somebody types
	term.attachCustomWheelEventHandler(() => false); // it scrolls the page, else it would press arrow keys
	term.onData(onkeys);
	term.textarea.ariaLabel = 'Screen of the machine';
	const font = term.options.fontFamily;
	// it measures characters in whole pixels, by 32: a long line would end some pixels beside its place
	for (const el of parent.querySelectorAll('.xterm-char-measure-element')) Object.defineProperty(el, 'offsetWidth', { get: () => el.getBoundingClientRect().width });
	const ruler = document.createElement('canvas').getContext('2d');
	// xterm.js rounds the height of a font up to whole pixels, and browsers measure it differently, by a hair above 16 in
	// Firefox: 50 rows were 50 pixels too high then. So the height of a row is given, and this is the factor for it
	function spacing(size, family, row) {
		ruler.font = `${size}px ${family}`;
		const { fontBoundingBoxAscent: up, fontBoundingBoxDescent: down } = ruler.measureText('W');
		return Math.max(1, (Math.round(row * devicePixelRatio) + 0.01) / Math.ceil((up + down) * devicePixelRatio));
	}
	// Firefox knows only some widths, and takes the next one, which may be too wide
	function narrow(size, family, most) {
		for (let less = 0; less < 20; less++) {
			ruler.font = `${size - less / 20}px ${family}`;
			if (ruler.measureText('W').width <= most + 0.002) return size - less / 20;
		}
		return size;
	}
	let last = '';
	return {
		// row: the height of one. exact: it lies on a picture as on the monitor. room: not wider than that
		show({ rows, cols, size, row, x, y, menu, exact, room }) {
			term.textarea.inputMode = menu ? 'none' : ''; // no keyboard of a phone over the menu, it has buttons
			// Size, font and text go through the queue of xterm.js together: it writes later, and of two sizes within a
			// moment the wrong one would stay. Emptied before: it keeps what a smaller one cuts off, and its edge would show
			const resized = last !== (last = cols + 'x' + rows.length);
			term.write(resized ? '\x1b[0m\x1b[2J' : '', () => {
				const fontFamily = exact ? `'Menu Mono', ${font}` : menu ? font : `'Screen Mono', ${font}`;
				const fits = room ? narrow(size, fontFamily, room / cols) : size;
				Object.assign(term.options, { lineHeight: 1, fontFamily, fontSize: fits });
				term.options.lineHeight = spacing(fits, fontFamily, row);
				if (resized) term.resize(cols, rows.length);
			});
			term.write('\x1b[H' + rows.map((r) => '\x1b[0m\x1b[K' + r).join('\r\n') + (menu ? '\x1b[?25l' : `\x1b[?25h\x1b[${y + 1};${x + 1}H`));
		},
		destroy: () => term.dispose()
	};
}

// A console: as large as parent, onkeys gets what is typed as bytes, onsize the columns and rows.
export function createConsole(parent, { onkeys, onsize }) {
	const term = open(parent, { theme: theme(parent), minimumContrastRatio: 4.5, fontWeight: 500, fontWeightBold: 700, fontSize: matchMedia('(width < 40rem)').matches ? 12 : 14, scrollback: 5000, cursorBlink: true },
		(ev) => ev.key === 'Tab' && ev.shiftKey);
	const fit = new FitAddon();
	term.loadAddon(fit);
	fit.fit();
	term.onData((text) => onkeys(new TextEncoder().encode(text)));
	term.onBinary((text) => onkeys(Uint8Array.from(text, (c) => c.charCodeAt(0))));
	term.onResize(({ cols, rows }) => onsize(cols, rows));
	const arrow = (letter) => `\x1b${term.modes.applicationCursorKeysMode ? 'O' : '['}${letter}`;
	// xterm.js takes no finger: it scrolls back, or moves in less and vim
	let y = 0;
	parent.addEventListener('touchstart', (ev) => (y = ev.touches[0].clientY), { passive: true });
	parent.addEventListener('touchmove', (ev) => {
		if (ev.touches.length > 1) return;
		ev.preventDefault();
		const row = parent.clientHeight / term.rows, lines = Math.trunc((y - ev.touches[0].clientY) / row);
		y -= lines * row;
		if (term.buffer.active.type === 'normal') term.scrollLines(lines);
		else if (lines) term.input(arrow(lines > 0 ? 'B' : 'A').repeat(Math.abs(lines)));
	}, { passive: false });
	const watch = new ResizeObserver(() => fit.fit());
	watch.observe(parent);
	return {
		term,
		arrow,
		destroy() {
			watch.disconnect();
			term.dispose();
		}
	};
}
