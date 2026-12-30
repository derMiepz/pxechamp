<script>
	// The cat of the theme Cats: it lies on the first card and looks at the mouse, and it sleeps while no machine does
	// anything. A double click brings the next cat. Loaded by the layout only with this theme.
	import { data, needsLogin, needsSetup } from '#lib/store.svelte.js';
	import style from './cats.css?url'; // a plain import would load it with every theme

	// each picture has six on top of each other, see cats.css. Where its tail begins: x and y there
	const pictures = import.meta.glob('./*.webp', { eager: true, query: '?url', import: 'default' });
	const cats = [['calico', 649, 332], ['ginger_tabby', 649, 332], ['silver_tabby', 649, 332], ['siamese', 614, 328], ['tuxedo', 591, 335]];
	const KEY = 'pxechamp-cat';
	let n = $state(+(localStorage.getItem(KEY) ?? 0) % cats.length || 0);

	let styled = $state(false), cat = $state(), look = $state({ x: 0, y: 0 }), petted = $state(false), timer;
	const asleep = $derived(!needsSetup() && !needsLogin() && data.loaded && !data.clients.some((c) => Date.now() - Date.parse(c.last_seen) < 60 * 60_000));

	function move(ev) {
		if (!cat || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
		const r = cat.getBoundingClientRect(), x = ev.clientX - r.left - r.width * 0.25, y = ev.clientY - r.top - r.height * 0.46;
		const far = Math.max(r.width / 3, Math.hypot(x, y));
		look = { x: (x / far) * 6, y: (y / far) * 4.5 };
	}
	function pet(ev) {
		if (!cat?.contains(ev.target)) return;
		petted = true;
		clearTimeout(timer);
		timer = setTimeout(() => (petted = false), 2000);
	}
	function next(ev) {
		if (cat?.contains(ev.target)) localStorage.setItem(KEY, (n = (n + 1) % cats.length));
	}
	$effect(() => () => clearTimeout(timer));
	// on the page: an empty list shows it, too
	$effect(() => document.documentElement.style.setProperty('--cat', `url(${pictures[`./${cats[n][0]}.webp`]})`));
</script>

<svelte:head><link rel="stylesheet" href={style} onload={() => (styled = true)} /></svelte:head>
<svelte:window onpointermove={move} onpointerdown={pet} ondblclick={next} />

{#if styled}
	<div class={['cat', petted ? 'petted' : asleep && 'asleep']} style="--x: {look.x}; --y: {look.y}; --tail-x: {cats[n][1]}; --tail-y: {cats[n][2]}" aria-hidden="true">
		{#each ['tail', 'iris', 'pupils', 'body', 'lids', 'curled'] as part, i (part)}<i class={part} style="--i: {i}"></i>{/each}
		<b bind:this={cat}></b>
		{#if petted}<span>prrr…</span>{:else if asleep}<span>z z z</span>{/if}
	</div>
{/if}
