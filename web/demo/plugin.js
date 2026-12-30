// The demo of the web UI: the same pages, with a server that is made up in the page (main.js). scripts/demo.sh builds it.
import adapter from '@sveltejs/adapter-static';
import fs from 'node:fs';
import path from 'node:path';
import { isoID, isos } from './made-up.js';

const dir = import.meta.dirname, src = path.resolve(dir, '../src');
export const base = process.env.DEMO_BASE ?? '/pxechamp/demo';
const out = path.resolve(dir, '../../build/demo');
const app = /^(?:\$app|.*\/runtime\/app)\/(navigation|state)(?:\/index\.js)?$/; // SvelteKit may have found the file already

export const demo = {
	name: 'demo',
	enforce: 'pre',
	resolveId(id, from) {
		if (/^virtual:demo-(state|base)$/.test(id)) return '\0' + id;
		const swap = from?.startsWith(src) && id.match(app);
		if (swap) return path.join(dir, swap[1] + '.js');
	},
	load(id) {
		if (id === '\0virtual:demo-base') return `export const base = ${JSON.stringify(base)}`;
		if (id === '\0virtual:demo-state') return { code: `export default ${fs.readFileSync(process.env.DEMO_STATE, 'utf8')}`, moduleType: 'js' };
	},
	// the server of the demo comes first, and its line on top of every page
	transform(code, id) {
		const [file, query] = id.split('?');
		if (query || !file.startsWith(src)) return;
		if (file.endsWith('routes/+layout.svelte')) {
			const changed = code.replace('<script>', `<script>\n\timport '${dir}/main.js';\n\timport DemoBanner from '${dir}/Banner.svelte';`).replace('<ModeWatcher />', '<DemoBanner />\n<ModeWatcher />');
			if (!changed.includes('<DemoBanner />')) this.error('no place for the line of the demo');
			return { code: changed, map: null };
		}
		if (file.endsWith('+page.js')) return { code: code.replace(/(redirect\(\d+, ['`])\//, `$1${base}/`), map: null };
	}
};

// GitHub Pages knows no fallback below the top of a site: each address is a file of its own
const policy = "default-src 'self' 'unsafe-inline' data: blob:; form-action 'none'";
const { adapt } = adapter({ pages: out, assets: out, fallback: '404.html' });
export const kit = {
	paths: { base },
	adapter: {
		name: 'demo',
		async adapt(builder) {
			await adapt(builder);
			const page = fs.readFileSync(path.join(out, '404.html'), 'utf8').replace('<meta charset="utf-8" />', `<meta charset="utf-8" />\n\t\t<meta http-equiv="Content-Security-Policy" content="${policy}" />\n\t\t<meta name="robots" content="noindex" />`).replaceAll('href="/', `href="${base}/`).replaceAll(`${base}${base}/`, `${base}/`);
			const { images } = JSON.parse(fs.readFileSync(process.env.DEMO_STATE, 'utf8'));
			const guide = fs.readdirSync(path.join(dir, '../../guide')).filter((f) => f.endsWith('.md') && f !== 'README.md').map((f) => f.slice(0, -3));
			const machines = ['10', '11', '12', '13', '14', '15', '16', '17'].map((n) => `00:00:5e:00:53:${n}`);
			// what stands for the part in [], a route that is not here ends the build
			const parts = { '/clients/[mac]': machines, '/install/[mac]': machines, '/images/[id]': [...images.map((e) => e.id), ...isos.map(([file, , name]) => isoID(file, name))], '/docs/[[page]]': ['', ...guide] };
			const pages = builder.routes.map((r) => r.id).filter((id) => !['/dev', '/themes'].includes(id)); // these two are for dev builds
			const names = pages.flatMap((id) => {
				if (!id.includes('[')) return id === '/' ? '/index' : id;
				if (!parts[id]) throw new Error(`web/demo/plugin.js does not know what to put into ${id}`);
				return parts[id].map((p) => id.replace(/\/\[.*/, p && '/' + p));
			});
			for (const name of ['404', ...names]) {
				const file = path.join(out, name + '.html');
				fs.mkdirSync(path.dirname(file), { recursive: true });
				fs.writeFileSync(file, page);
			}
		}
	}
};
