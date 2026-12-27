// Measures the picture of a graphical Linux on its page (TestPictureSpeed): node speed.mjs COOKIES MAC SECONDS
import { open } from './screen.mjs';
const [cookies, mac, seconds] = process.argv.slice(2);
const events = []; // of the pictures: time, bytes, areas
let size = [0, 0], wake = () => {};
const { input } = open(cookies, mac, (text, p, bytes) => {
	if (text) return;
	size = [p.w, p.h];
	events.push({ at: performance.now(), bytes, areas: [...p.areas, ...p.photos] });
	wake();
});
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const move = (x, y) => input(['p', Math.floor(x * 65535), Math.floor(y * 65535)]);

// from a move to the picture that shows the pointer there; between two places, with and without a pause before
async function latency(pause) {
	const took = [];
	for (let i = 0; i < 24; i++) {
		await sleep(pause + 13 * (i % 7));
		const [x, y] = i % 2 ? [0.3, 0.3] : [0.7, 0.72], seen = events.length, start = performance.now();
		move(x, y);
		const px = x * size[0], py = y * size[1];
		while (performance.now() < start + 3000) {
			const hit = events.slice(seen).find((e) => e.areas.some((a) => a.x <= px && px < a.x + a.w && a.y <= py && py < a.y + a.h));
			if (hit) {
				took.push(hit.at - start);
				break;
			}
			await Promise.race([sleep(500), new Promise((r) => (wake = r))]);
		}
	}
	took.sort((a, b) => a - b);
	return took.length ? `${took[took.length >> 1].toFixed()} ms, worst of ten ${took[Math.floor(took.length * 0.9)].toFixed()} ms (${took.length} of 24 seen)` : 'never seen';
}

await sleep(4000);
const first = await latency(2700), going = await latency(250);
// the pointer moves all the time
const start = performance.now();
let n = 0;
console.log('BEGIN');
for (; performance.now() < start + 1000 * seconds; n++) {
	const a = (n % 100) / 100;
	move(0.25 + 0.5 * a, 0.3 + 0.4 * Math.abs(0.5 - a));
	await sleep(15);
}
const got = events.filter((e) => e.at >= start);
console.log('END');
console.log(`${size[0]}x${size[1]}: ${(got.length / seconds).toFixed(1)} pictures a second, ${(got.reduce((s, e) => s + e.bytes, 0) / seconds / 1024).toFixed()} KiB a second, ${(n / seconds).toFixed()} moves a second; from a move to its picture ${going}; after a pause ${first}`);

// the whole screen changes four times a second: Ctrl+Alt+D shows the desktop, or the large window again
const count = (from) => {
	const e = events.filter((e) => e.at >= from), whole = e.filter((e) => e.areas.reduce((s, a) => s + a.w * a.h, 0) > (size[0] * size[1]) / 2);
	return `${(e.length / seconds).toFixed(1)} pictures a second, ${(whole.length / seconds).toFixed(1)} of them more than half of the screen, ${(e.reduce((s, e) => s + e.bytes, 0) / seconds / 1024).toFixed()} KiB a second`;
};
const press = (b, ...keys) => input(...keys.map((k) => ['k', k, b]));
async function toggle() {
	const from = performance.now();
	console.log('BEGIN');
	while (performance.now() < from + 1000 * seconds) press(1, 29, 56, 32), press(0, 32, 56, 29), await sleep(250);
	console.log('END');
	return count(from);
}
console.log('whole screen: ' + (await toggle()));
for (let i = 0; i < 2; i++) open(cookies, mac, () => {});
await sleep(2000);
console.log('whole screen, three browsers: ' + (await toggle()));
process.exit();
