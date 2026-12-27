<script>
	// The text screen of a machine, its boot menu or the console of its Linux, in xterm.js. Until that is loaded it is
	// plain text, which stays there for screen readers.
	import { MediaQuery } from 'svelte/reactivity';
	import { devicePixelRatio } from 'svelte/reactivity/window';

	// screen: as the server sends it (console.go). onkeys gets what is typed. large: as large as the box around it.
	// picture: the path of the one behind the menu. shape: the width by the height of the console of a Linux in a card
	let { screen, onkeys, large = false, picture = null, shape = $bindable(0) } = $props();
	const menu = $derived(!screen.linux);
	let box = $state(null), width = $state(0), room = $state(0), height = $state(0), terminal = $state.raw(null);
	const side = new MediaQuery('(pointer: coarse) and (orientation: landscape) and (height < 30rem)'); // as in layout.css

	const lines = $derived(screen.rows.map((r) => r.replace(/\x1b\[[\d;]*m/g, '')));
	const last = $derived(lines.findLastIndex((l) => l) + 1);
	const phone = $derived(side.current || width < 600);
	// the menu without its empty rows and columns where room is short, else one size whatever is on the screen
	const crop = $derived(menu && !exact && (phone || !large));
	const count = $derived(crop ? Math.max(15, last) : screen.rows.length);
	const rows = $derived(screen.rows.slice(0, count));
	const used = $derived(crop ? Math.max(1, ...lines.map((l) => l.length)) : screen.cols);
	// The font is as large as its box allows, that of a card is 4:3. All of the screen is in sight, only on a phone held
	// upright it scrolls sideways instead of getting too small.
	const pixel = $derived(1 / (devicePixelRatio.current ?? 1));
	const rowOf = (size) => Math.floor(Math.ceil((Math.round(size * 0.955) + Math.round(size * 0.245)) / pixel) * (menu ? 1.15 : 1)) * pixel; // its height, see terminal.css
	// On its picture the text lies as on the monitor: 9 pixels for a character, 32 at the left, above and below, 232 at
	// the right (menu.go). That of a machine in text mode has its place and size, too: 80 columns fit, 100 get smaller.
	// A picture so large that this gets too small to read is only behind the text.
	let across = $state(0), down = $state(0); // the pixels of the picture
	const scale = $derived(Math.min(width / (across || 1024), (large ? room : width * 0.75) / (down || 768)));
	const wide = $derived((across || 1024) * scale), high = $derived((down || 768) * scale);
	const whole = (n) => Math.floor(n * scale / pixel + 0.1) * pixel; // sharp, and at most a tenth too large
	const cell = $derived(Math.min(9, Math.floor(((across || 1024) - 264) / screen.cols)));
	const line = $derived(whole(Math.min(Math.ceil((cell * 19) / 9), Math.floor(((down || 768) - 64) / screen.rows.length)))); // 16 pixels with BIOS, 19 with UEFI
	const exact = $derived(!!picture && whole(cell) >= 6);
	const flat = (size) => Math.round(size * 0.83) + Math.round(size * 0.22); // the height of its font, see terminal.css
	// The console of a Linux fills the width, or the height of the window: its characters are no whole pixels wide when that
	// would leave an edge
	const fill = $derived.by(() => {
		if (menu || phone || !width) return null;
		const { cols, rows } = { cols: screen.cols, rows: screen.rows.length }, tall = (large ? room : width * 0.75) - 16;
		const most = Math.max(3, Math.min(width / cols, tall / rows / 2));
		const sharp = Math.floor(most / pixel + 0.001) * pixel, wide = sharp < most * 0.985 ? most : sharp;
		return { size: wide / 0.6, row: Math.max(1, Math.min(Math.floor(tall / rows / pixel), Math.round((2 * wide) / pixel))) * pixel };
	});
	$effect(() => {
		if (fill && !large) shape = width / (fill.row * screen.rows.length + 16);
	});
	const size = $derived.by(() => {
		if (fill) return fill.size;
		if (exact) {
			let across = whole(cell);
			while (flat(across / 0.6) > line) across -= pixel;
			return across / 0.6;
		}
		const cols = menu && side.current ? Math.max(used, Math.min(80, screen.cols)) : screen.cols;
		const least = !phone || side.current ? 5 : menu ? 10 : 7;
		const tall = large ? room - 16 : side.current ? height - 32 : phone ? Infinity : width * 0.75 - 16;
		// a character is whole pixels wide, 0.6 em: sharp, and no gaps in blocks
		const step = pixel / 0.6;
		let wide = Math.floor(width / cols / 0.6 / step + 0.001);
		while (wide * step > least && rowOf(wide * step) * count > tall) wide--;
		return Math.max(Math.ceil(least / step), wide) * step;
	});

	$effect(() => {
		let gone = false;
		import('#lib/terminal.js').then(({ createScreen }) => gone || (terminal = createScreen(box, { onkeys: typed, leaves })), () => {}); // the text stays
		return () => {
			gone = true;
			terminal?.destroy();
		};
	});
	const row = $derived(fill?.row ?? (exact ? line : rowOf(size)));
	$effect(() => terminal?.show({ rows, cols: used, size, row, x: screen.x, y: screen.y, menu, exact, room: fill && width }));

	const leaves = (ev) => ev.key === 'Tab' && (menu || ev.shiftKey);
	// the console of Linux has others for some: F1 to F5, Home, End
	const linuxKeys = { '\x1bOP': '\x1b[[A', '\x1bOQ': '\x1b[[B', '\x1bOR': '\x1b[[C', '\x1bOS': '\x1b[[D', '\x1b[15~': '\x1b[[E', '\x1b[H': '\x1b[1~', '\x1b[F': '\x1b[4~' };
	const menuKeys = /^(\x1b|\x1b\[([A-DHF]|[356]~)|[ -~\r\x7f]+)$/;
	function typed(text) {
		if (!menu) onkeys(linuxKeys[text] ?? text);
		else if (menuKeys.test(text)) onkeys(text);
	}
</script>

<svelte:window bind:innerHeight={height} />

<div bind:clientWidth={width} bind:clientHeight={room} style:min-height={picture && !large ? `${high}px` : null} class={['focus-within:ring-ring rounded-md bg-black font-mono focus-within:ring-2', picture ? 'relative overflow-clip' : fill ? 'overflow-clip' : 'overflow-x-auto', !exact && 'py-2', (large || !menu) && 'grid [place-content:safe_center]', large && 'h-[100cqh] w-[100cqw]']}>
	{#if picture}
		<img src={picture} alt="" bind:naturalWidth={across} bind:naturalHeight={down} class="absolute inset-0 m-auto object-contain" style:width="{wide}px" style:height="{high}px" />
	{/if}
	<div class="relative" style={exact ? `width: ${wide}px; height: ${high}px; padding: ${32 * scale}px 0 0 ${32 * scale}px` : null}>
	<!-- copied with the rest of the card it keeps its lines, which sr-only takes away -->
	<pre class={terminal ? 'sr-only whitespace-pre!' : 'leading-[1.2] text-[#aaa]'} style:font-size="{size}px">{lines.slice(0, terminal ? last : count).join('\n')}</pre>
	<!-- nothing to scroll back: the bar of xterm.js is not seen, but takes room. The box is black, or has the picture -->
	<!-- the height of its rows: out of sight, xterm.js takes a new size only later. clip: what it measures with stands out
	     below, and Firefox scrolled there when the keyboard came -->
	<div bind:this={box} style:height={exact ? null : `${row * count}px`} class={['overflow-clip [&_.scrollbar]:hidden [&_.xterm-viewport]:hidden', !terminal && 'hidden', fill && 'screen-rows']}></div>
	</div>
</div>
