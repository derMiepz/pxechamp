// The other side of pack() in watcher/picture.c and of watcher/jpeg.c: the tiles that tiles.go passes on become a
// picture. A message: width and height of the picture, 2 bytes each; then for each run of tiles the number of the
// first one (2 bytes), how many (1 byte), pack(). 0 tiles: it is one as JPEG, its size (2 bytes) and its scan follow.
const TILE = 64, BLACK = 0xff000000 | 0, MAX = 3840 * 2160;

// What comes before the scans: the tables of jpeg.c, and a new start after each tile. So many tiles, one below the
// other, are one JPEG. Not more than STRIP: graphics cards have a limit for the height, and strips unpack side by side.
const HEAD = Uint8Array.from(atob('/9j/2wCEAAYEBQYFBAYGBQYHBwYIChAKCgkJChQODwwQFxQYGBcUFhYaHSUfGhsjHBYWICwgIyYnKSopGR8tMC0oMCUoKSgBBwcHCggKEwoKEygaFhooKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKP/AABEIAAAAQAMBIQACEQEDEQH/xAGiAAABBQEBAQEBAQAAAAAAAAAAAQIDBAUGBwgJCgsQAAIBAwMCBAMFBQQEAAABfQECAwAEEQUSITFBBhNRYQcicRQygZGhCCNCscEVUtHwJDNicoIJChYXGBkaJSYnKCkqNDU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6g4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2drh4uPk5ebn6Onq8fLz9PX29/j5+gEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoLEQACAQIEBAMEBwUEBAABAncAAQIDEQQFITEGEkFRB2FxEyIygQgUQpGhscEJIzNS8BVictEKFiQ04SXxFxgZGiYnKCkqNTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqCg4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2dri4+Tl5ufo6ery8/T19vf4+fr/3QAEACD/2gAMAwEAAhEDEQA/AA=='), (c) => c.charCodeAt(0));
const HEIGHT = 141, STRIP = 128;

function strip(scans) {
	const b = new Uint8Array(scans.reduce((n, s) => n + s.length + 2, HEAD.length)), h = scans.length * TILE;
	b.set(HEAD), (b[HEIGHT] = h >> 8), (b[HEIGHT + 1] = h);
	let i = HEAD.length;
	scans.forEach((s, n) => {
		b.set(s, i), (i += s.length);
		(b[i++] = 0xff), (b[i++] = n < scans.length - 1 ? 0xd0 + (n % 8) : 0xd9);
	});
	return b;
}

// paint unpacks the message b (Uint8Array) into the picture that the last call returned (null: there is none) and
// returns it: w, h, pix (one Uint32 for each pixel, as ImageData has them), the areas of pix that changed, and where
// the tiles of the strips belong. It throws when b is broken; then the picture is lost, and all of it has to come again.
export function paint(picture, b) {
	const w = b[0] | (b[1] << 8), h = b[2] | (b[3] << 8), across = Math.ceil(w / TILE);
	if (b.length < 4 || !w || !h || w * h > MAX) throw new Error('not a picture');
	const p = picture?.w === w && picture.h === h ? picture : { w, h, pix: new Uint32Array(w * h).fill(BLACK) };
	const scans = [];
	(p.areas = []), (p.photos = []);
	for (let i = 4; i < b.length; ) {
		if (i + 3 > b.length) throw new Error('a broken tile');
		const at = b[i] | (b[i + 1] << 8), tiles = b[i + 2] || 1, x = (at % across) * TILE, y = Math.floor(at / across) * TILE;
		if (y >= h || x + (tiles - 1) * TILE >= w) throw new Error('not a tile');
		const wide = Math.min(w - x, tiles * TILE), high = Math.min(h - y, TILE);
		if (b[i + 2]) {
			i = unpack(b, i + 3, p.pix, y * w + x, wide, high, w);
			const last = p.areas.at(-1);
			if (last?.y === y && last.x + last.w === x) last.w += wide;
			else p.areas.push({ x, y, w: wide, h: high });
		} else {
			const from = i + 5;
			i = from + (b[i + 3] | (b[i + 4] << 8));
			if (!(i > from && i <= b.length)) throw new Error('a broken tile');
			scans.push(b.subarray(from, i));
			p.photos.push({ x, y, w: wide, h: high });
		}
	}
	p.strips = [];
	for (let n = 0; n < scans.length; n += STRIP) p.strips.push(strip(scans.slice(n, n + STRIP)));
	return p;
}

// show draws the message b on a canvas, all at once; picture as in paint(). The next one has to wait until it is done.
// The JPEGs come last: the store sends one only while nothing newer covers it.
export async function show(canvas, picture, b) {
	const p = paint(picture, b);
	const images = await Promise.all(p.strips.map((s) => createImageBitmap(new Blob([s], { type: 'image/jpeg' }))));
	const ctx = canvas.getContext('2d');
	if (canvas.width !== p.w || canvas.height !== p.h) (canvas.width = p.w), (canvas.height = p.h);
	if (p.areas.length) {
		const all = new ImageData(new Uint8ClampedArray(p.pix.buffer), p.w, p.h);
		for (const a of p.areas) ctx.putImageData(all, 0, 0, a.x, a.y, a.w, a.h);
	}
	p.photos.forEach((a, n) => ctx.drawImage(images[Math.floor(n / STRIP)], 0, (n % STRIP) * TILE, a.w, a.h, a.x, a.y, a.w, a.h));
	images.forEach((i) => i.close());
	return p;
}

// unpack writes w times h pixels to pix from `to` on, in lines of stride, and returns where b goes on.
function unpack(b, i, pix, to, w, h, stride) {
	const seen = new Int32Array(64).fill(BLACK), first = to + w, end = to + h * stride;
	let last = BLACK, line = first; // last: as in pix, 0xffBBGGRR; line: where this line ends
	while (to < end) {
		const c = b[i++]; // undefined after the end
		if (c < 0x20 || c >> 6 === 1) {
			const up = c < 0x20, most = up ? 31 : 63;
			let n = (c & most) + 1;
			if (n > most) n = b[i++] | (b[i++] << 8);
			if (i > b.length || !n || (up && line === first)) throw new Error('a broken tile');
			while (n) {
				if (to >= end) throw new Error('a broken tile');
				const stop = Math.min(line, to + n);
				n -= stop - to;
				if (up) {
					for (; to < stop; to++) pix[to] = pix[to - stride];
					last = pix[to - 1];
				} else for (; to < stop; to++) pix[to] = last;
				if (to === line) to += stride - w, line += stride;
			}
			continue;
		}
		if (c >> 6 === 2) last = seen[c & 63];
		else if (c === 0xea) last = BLACK | b[i++] | (b[i++] << 8) | (b[i++] << 16);
		else {
			let red = last & 255, green = (last >> 8) & 255, blue = (last >> 16) & 255;
			if (c >> 6 === 3) red += ((c >> 4) & 3) - 2, green += ((c >> 2) & 3) - 2, blue += (c & 3) - 2;
			else {
				const step = (c & 31) - 16, d = b[i++];
				red += step + (d >> 4) - 8, green += step, blue += step + (d & 15) - 8;
			}
			last = BLACK | (red & 255) | ((green & 255) << 8) | ((blue & 255) << 16);
		}
		if (i > b.length) throw new Error('a broken tile');
		seen[Math.imul(((last & 255) << 16) | (last & 0xff00) | ((last >> 16) & 255), 0x9e3779b1) >>> 26] = last;
		pix[to++] = last;
		if (to === line) to += stride - w, line += stride;
	}
	return i;
}
