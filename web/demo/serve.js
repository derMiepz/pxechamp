// Shows build/demo on 127.0.0.1:5190 as GitHub Pages does: node web/demo/serve.js
import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import { base } from './plugin.js';

const dir = path.resolve(import.meta.dirname, '../../build/demo');
const types = { html: 'text/html; charset=utf-8', js: 'text/javascript', css: 'text/css', json: 'application/json', svg: 'image/svg+xml', png: 'image/png', webp: 'image/webp', woff2: 'font/woff2', txt: 'text/plain; charset=utf-8', md: 'text/plain; charset=utf-8' };

http.createServer((req, res) => {
	const url = decodeURIComponent(new URL(req.url, 'http://x').pathname);
	if (!url.startsWith(base + '/')) return res.writeHead(url === '/' || url === base ? 302 : 404, { Location: base + '/' }).end();
	const name = path.join(dir, path.normalize(url.slice(base.length)));
	const file = [name, name + '.html', path.join(name, 'index.html')].find((f) => fs.statSync(f, { throwIfNoEntry: false })?.isFile());
	res.writeHead(file ? 200 : 404, { 'Content-Type': types[path.extname(file ?? '404.html').slice(1)] ?? 'application/octet-stream' });
	fs.createReadStream(file ?? path.join(dir, '404.html')).on('error', () => res.end()).pipe(res); // no build at the moment
}).listen(5190, '127.0.0.1', () => console.log(`http://127.0.0.1:5190${base}/`));
