// How fast the downloads and uploads are: the mean of the last 5 seconds, a new number once a second, so that it does not jump.
const SPAN = 5000, EVERY = 1000; // ms
const runs = {}; // by key: { what, samples: [[ms, bytes]], told, timer }
const speeds = $state({}); // by key: bytes per second

// done: the bytes so far. what: the phase or the file, with another one it starts anew
export function measure(key, done, what = '') {
	const now = performance.now();
	let r = runs[key];
	if (r?.what !== what || done < r.samples.at(-1)[1]) {
		forget(key);
		r = runs[key] = { what, samples: [], told: now };
	}
	r.samples.push([now, done]);
	while (r.samples[1]?.[0] <= now - SPAN) r.samples.shift();
	clearTimeout(r.timer);
	r.timer = setTimeout(forget, SPAN, key); // it stands still, or it is over
	if (now - r.told < EVERY) return;
	r.told = now;
	const [since, before] = r.samples[0];
	speeds[key] = ((done - before) / (now - since)) * 1000;
}

export function forget(key) {
	clearTimeout(runs[key]?.timer);
	delete runs[key];
	delete speeds[key];
}

// " · 45 MB/s", '' = not known
export function speedText(key) {
	const mb = (speeds[key] ?? 0) / 1e6;
	return mb < 0.05 ? '' : ` · ${mb.toFixed(mb < 9.95 ? 1 : 0)} MB/s`;
}
