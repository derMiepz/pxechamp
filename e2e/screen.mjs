// The screen of a machine as its page gets it, unpacked by the code of the page: node screen.mjs COOKIES MAC SECONDS
// [KEY...] prints what came within SECONDS as JSON; it presses the keys (codes of Linux, 42+68: together; X,Y: a click
// there, 0 to 1; de=TEXT: what Paste types for that layout, windows=TEXT) after 2 seconds. SECONDS "end": until the screen of iPXE is gone, at most a minute.
import fs from 'node:fs';
import { paint } from '../web/src/lib/tiles.js';
import { characters, typist } from '../web/src/lib/typing.js';

// cookies: the file of curl
export function open(cookies, mac, onmessage) {
	const cookie = fs.readFileSync(cookies, 'utf8').split('\n').map((l) => l.split('\t')).filter((f) => f.length === 7).map((f) => f[5] + '=' + f[6]).join('; ');
	const ws = new WebSocket(`ws://10.99.0.2:7930/api/clients/${mac}/screen`, { headers: { cookie } });
	ws.binaryType = 'arraybuffer';
	let picture = null;
	ws.onmessage = ({ data }) => {
		if (typeof data !== 'string') picture = paint(picture, new Uint8Array(data));
		onmessage(typeof data === 'string' ? data : null, picture, data.byteLength ?? data.length);
		ws.send('');
	};
	ws.onerror = (e) => (console.error(e.message ?? e.error), process.exit(1));
	return { ws, input: (...events) => ws.send(Uint8Array.from(events.flatMap(([what, a, b]) => [what.charCodeAt(0), a, a >> 8, b, b >> 8]))) };
}

if (process.argv[1].endsWith('screen.mjs')) {
	const [cookies, mac, seconds, ...keys] = process.argv.slice(2);
	const texts = [], pictures = [];
	const base64 = (b) => Buffer.from(b).toString('base64');
	const print = () => process.stdout.write(JSON.stringify({ texts, pictures }), () => process.exit());
	const { ws, input } = open(cookies, mac, (text, p) => {
		if (text) {
			const screen = JSON.parse(text);
			if (seconds === 'end' && texts.length && (!screen || screen.linux)) print();
			return texts.push(text);
		}
		const line = (a, y) => new Uint8Array(p.pix.buffer, 4 * ((a.y + y) * p.w + a.x), 4 * a.w);
		pictures.push({ w: p.w, h: p.h, photos: p.photos, strips: p.strips.map(base64),
			areas: p.areas.map((a) => ({ ...a, pix: base64(Buffer.concat(Array.from({ length: a.h }, (_, y) => line(a, y)))) })) });
	});
	ws.onopen = () => {
		const press = (k) => {
			const [, layout, text] = k.match(/^([a-z]+)=(.*)$/s) ?? [];
			if (layout) return [...text].forEach((c, i) => setTimeout(() => input(...(layout === 'windows' ? characters : typist(layout))(c).map((e) => [e.t, e.a, e.b])), 30 * i));
			const [x, y] = k.split(',').map((v) => Math.round(v * 65535)), codes = k.split('+').map(Number);
			if (k.includes(',')) input(['p', x, y], ['b', 0, 1], ['b', 0, 0]);
			else input(...codes.map((c) => ['k', c, 1])), input(...codes.reverse().map((c) => ['k', c, 0]));
		};
		keys.forEach((k, i) => setTimeout(() => press(k), 2000 + 200 * i));
		setTimeout(print, seconds === 'end' ? 60000 : 1000 * seconds);
	};
}
