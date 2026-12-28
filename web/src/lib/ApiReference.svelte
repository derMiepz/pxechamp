<script module>
	// Scalar's standalone build and our description, both from this server. (Not in the package's
	// exports, hence the path.) The build keeps only its .gz, see package.json
	import scalarUrl from '../../node_modules/@scalar/api-reference/dist/browser/standalone.js?url';
	import fontUrl from '@fontsource-variable/geist/files/geist-latin-wght-normal.woff2?url';

	const config = () => ({
		url: `${location.origin}/openapi.yaml`,
		servers: [{ url: location.origin }],
		telemetry: false,
		withDefaultFonts: false,
		agent: { disabled: true },
		mcp: { disabled: true },
		showDeveloperTools: 'never',
		hideClientButton: true,
		hideDarkModeToggle: true,
		documentDownloadType: 'none',
		defaultHttpClient: { targetKey: 'shell', clientKey: 'curl' }
	});

	// the colors of the theme for Scalar's
	const colors = {
		'color-1': '--foreground',
		'color-2': '--muted-foreground',
		'color-3': '--muted-foreground',
		'color-accent': '--link',
		'background-1': '--background',
		'background-2': '--card',
		'background-3': '--secondary',
		'background-accent': '--muted',
		'border-color': '--border',
		'button-1': '--primary',
		'button-1-hover': '--primary',
		'button-1-color': '--primary-foreground'
	};
	function style() {
		const root = getComputedStyle(document.documentElement);
		const vars = Object.entries(colors).map(([to, from]) => `--scalar-${to}: ${root.getPropertyValue(from)};`);
		return `@font-face { font-family: Geist; src: url(${new URL(fontUrl, location.href)}); font-weight: 100 900; }
			.light-mode, .dark-mode { ${vars.join(' ')} --scalar-font: Geist, sans-serif; }`;
	}
</script>

<script>
	// The API reference, in an iframe: Scalar brings its own Tailwind, which would clash with ours. It has our
	// origin, so "Test Request" works with the login of the page. The policy keeps everything on this server;
	// in Firefox 'self' is nothing in a srcdoc, so our address stands there, too.
	import { mode, theme } from 'mode-watcher';

	const page = (dark) => `<!doctype html><html style="color-scheme: ${dark ? 'dark' : 'light'}"><head><meta charset="utf-8"><meta name="darkreader-lock">
		<meta http-equiv="Content-Security-Policy" content="default-src 'self' ${location.origin} 'unsafe-inline' data: blob:">
		<meta name="viewport" content="width=device-width"><link rel="icon" href="data:,"></head><body><div id="app"></div>
		<script type="module" src="${scalarUrl}"><\/script>
		<script type="module">Scalar.createApiReference('#app', ${JSON.stringify({ ...config(), forceDarkModeState: dark ? 'dark' : 'light', customCss: style() })})<\/script></body></html>`;

	let srcdoc = $state('');
	$effect(() => {
		theme.current;
		const dark = mode.current === 'dark';
		const frame = requestAnimationFrame(() => (srcdoc = page(dark))); // mode-watcher has changed <html> by then
		return () => cancelAnimationFrame(frame);
	});
</script>

<!-- wider than the page: Scalar hides its list of requests below 1000px -->
<iframe title="API reference" {srcdoc} class="h-[calc(100dvh-10.5rem)] min-h-96 w-[calc(100vw-3rem)] shrink-0 self-center rounded-xl border"></iframe>
