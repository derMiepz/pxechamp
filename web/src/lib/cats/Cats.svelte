<script>
	// The cat of the theme Cats: it lies on the first card and looks at the mouse, and it sleeps while no machine does
	// anything. Loaded by the layout only with this theme.
	import { data, needsLogin, needsSetup } from '#lib/store.svelte.js';
	import style from './cats.css?url'; // a plain import would load it with every theme

	let styled = $state(false), cat = $state(), look = $state({ x: 0, y: 0 }), petted = $state(false), timer;
	const asleep = $derived(!needsSetup() && !needsLogin() && data.loaded && !data.clients.some((c) => Date.now() - Date.parse(c.last_seen) < 60 * 60_000));
	const closed = $derived(asleep || petted);

	function move(ev) {
		if (!cat || closed || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
		const r = cat.getBoundingClientRect(), x = ev.clientX - r.left - r.width * 0.3, y = ev.clientY - r.top - r.height * 0.5;
		const far = Math.max(60, Math.hypot(x, y));
		look = { x: (x / far) * 2.5, y: (y / far) * 2.5 };
	}
	function pet(ev) {
		if (!cat?.contains(ev.target)) return;
		petted = true;
		clearTimeout(timer);
		timer = setTimeout(() => (petted = false), 2000);
	}
	$effect(() => () => clearTimeout(timer));
</script>

<svelte:head><link rel="stylesheet" href={style} onload={() => (styled = true)} /></svelte:head>
<svelte:window onpointermove={move} onpointerdown={pet} />

{#if styled}
	<div class={['cat', closed && 'closed']} aria-hidden="true">
		<svg bind:this={cat} viewBox="0 0 172 88" width="172" height="88">
			<path class="tail" d="M138 78c22 2 30-18 20-32-5-7-2-13 4-14" />
			<path class="fur" d="M36 87C30 52 62 35 98 37c34 2 50 26 45 50Z" />
			<path class="stripes" d="M94 40q4 9 0 17M110 41q5 9 1 18M125 47q5 8 2 16" />
			<path class="fur ears" d="M23 34 21 10 41 23ZM53 23 73 10 71 34Z" />
			<path class="pink" d="M27 27 26 17 35 23ZM59 23 68 17 67 27Z" />
			<ellipse class="fur" cx="47" cy="47" rx="31" ry="26" />
			<path class="stripes" d="M47 22v9M39 24l2 7M55 24l-2 7" />
			<ellipse class="belly" cx="47" cy="58" rx="12" ry="8" />
			{#if closed}
				<path class="lines" d="M29 47q6 5 12 0M53 47q6 5 12 0" />
			{:else}
				<g class="eyes">
					<ellipse class="eye" cx="35" cy="46" rx="6.5" ry="7" />
					<ellipse class="eye" cx="59" cy="46" rx="6.5" ry="7" />
					<g transform="translate({look.x} {look.y})">
						<path class="pupil" d="M35 40.5q4 5.5 0 11q-4-5.5 0-11M59 40.500q4 5.5 0 11q-4-5.5 0-11" />
						<circle cx="36.5" cy="43.5" r="1.3" fill="#fff" /><circle cx="60.5" cy="43.5" r="1.3" fill="#fff" />
					</g>
				</g>
			{/if}
			<path class="nose" d="M44 53.500h6l-3 3.500Z" />
			<path class="lines" d="M47 57q-3 5-7 2M47 57q3 5 7 2" />
			<path class="lines thin" d="M22 54 8 51M22 59 8 60M72 54l14-3M72 59l14 1" />
			<ellipse class="fur paw" cx="38" cy="82" rx="11" ry="6" /><ellipse class="fur paw" cx="63" cy="82" rx="11" ry="6" />
			<path class="lines thin" d="M35 81v4M41 81v4M60 81v4M66 81v4" />
		</svg>
		{#if petted}<span>prrr…</span>{:else if asleep}<span>z z z</span>{/if}
	</div>
{/if}
