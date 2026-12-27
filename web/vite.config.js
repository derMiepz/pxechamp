import tailwindcss from '@tailwindcss/vite';
import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';
import { guide } from './guide.js';
import { licences } from './licences.js';
import { demo, kit } from './demo/plugin.js';

// --mode demo: the web UI without a server (scripts/demo.sh)
export default defineConfig(({ mode }) => ({
	plugins: [
		mode === 'demo' && demo,
		guide,
		licences,
		tailwindcss(),
		sveltekit({
			compilerOptions: {
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},
			// precompress: .br and .gz next to every file, the Go server sends them to browsers that accept them
			adapter: adapter({ fallback: 'index.html', precompress: true }),
			...(mode === 'demo' && kit)
		})
	],
	// the licence texts of the npm packages in the scripts; licences.js adds the others
	build: { license: { fileName: 'THIRD-PARTY-WEB.md' } },
	// everything the Go server answers itself goes to it (scripts/watch.sh runs it on :8181)
	// 127.0.0.1 and *.localhost: vmchamp-forward connects over IPv4 with the host name NAME.localhost
	server: {
		host: '127.0.0.1',
		allowedHosts: ['.localhost'],
		fs: { allow: ['../guide'] },
		proxy: Object.fromEntries(
			['/api', '/boot.ipxe', '/files', '/splash.png', '/healthz'].map((p) => [
				p,
				{
					target: 'http://localhost:8181',
					ws: true, // the console
					// the Go server restarted: end the browser's side too, or its event stream hangs
					configure: (proxy) => proxy.on('proxyRes', (from, _, to) => from.on('error', () => to.destroy()))
				}
			])
		)
	}
}));
