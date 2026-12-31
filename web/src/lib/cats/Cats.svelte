<script>
	// The cat of the theme Cats: it lies on the first card and looks at the mouse, and it sleeps when nobody does anything
	// here for 5 minutes. A click purrs, a double click brings another cat with a meow. Loaded by the layout only with this theme.
	import style from './cats.css?url'; // a plain import would load it with every theme
	import meow from './meow.mp3?url';
	import purr from './purr.mp3?url';

	// each picture has six on top of each other, see cats.css. Where its tail begins: x and y there
	const pictures = import.meta.glob('./*.webp', { eager: true, query: '?url', import: 'default' });
	const cats = [['calico', 649, 348], ['ginger_tabby', 649, 348], ['silver_tabby', 649, 348], ['siamese', 614, 344], ['tuxedo', 591, 351]];
	const KEY = 'pxechamp-cat';
	// a random one in each new tab, which keeps it
	let n = $state(+(sessionStorage.getItem(KEY) ?? Math.floor(Math.random() * cats.length)) % cats.length || 0);
	$effect(() => sessionStorage.setItem(KEY, n));

	let styled = $state(false), cat = $state(), look = $state({ x: 0, y: 0 }), petted = $state(false), timer;
	let mouse, last = 0, frame = 0, sound;
	let asleep = $state(false), idle;
	function wake() {
		asleep = false;
		clearTimeout(idle);
		idle = setTimeout(() => (asleep = true), 5 * 60_000);
	}
	wake();

	function move(ev) {
		if (ev.clientX === mouse?.clientX && ev.clientY === mouse.clientY) return; // only the page has moved
		mouse = ev;
		wake();
		if (matchMedia('(prefers-reduced-motion: reduce)').matches) return;
		if (!frame) (last = performance.now()), (frame = requestAnimationFrame(follow));
	}
	// the eyes go after the mouse, softly and a little later
	function follow(now) {
		frame = 0;
		if (!cat) return;
		const r = cat.getBoundingClientRect(), x = mouse.clientX - r.left - r.width * 0.25, y = mouse.clientY - r.top - r.height * 0.48;
		const far = Math.max(r.width, Math.hypot(x, y)), dx = (x / far) * 5 - look.x, dy = (y / far) * 3 - look.y;
		if (Math.hypot(dx, dy) < 0.02) return;
		const part = 1 - Math.exp(-Math.min(now - last, 50) / 220);
		look = { x: look.x + dx * part, y: look.y + dy * part };
		last = now;
		frame = requestAnimationFrame(follow);
	}
	// never two at once. A sound that can not be played is left out
	function say(url) {
		sound?.pause();
		sound = new Audio(url);
		sound.play().catch(() => {});
	}
	function pet(ev) {
		if (!cat?.contains(ev.target)) return;
		petted = true;
		say(purr);
		clearTimeout(timer);
		timer = setTimeout(() => (petted = false), 2000);
	}
	function next(ev) {
		if (!cat?.contains(ev.target)) return;
		n = (n + 1 + Math.floor(Math.random() * (cats.length - 1))) % cats.length;
		petted = false; // to see its eyes
		say(meow);
	}
	// slower while it is petted. Another animation-duration would make the tail jump
	$effect(() => {
		const rate = petted ? 0.5 : 1;
		cat?.parentElement.querySelector('.tail').getAnimations().forEach((a) => a.updatePlaybackRate(rate));
	});
	$effect(() => () => (clearTimeout(timer), clearTimeout(idle), cancelAnimationFrame(frame), sound?.pause()));
</script>

<svelte:head><link rel="stylesheet" href={style} onload={() => (styled = true)} /></svelte:head>
<svelte:window onpointermove={move} onpointerdown={wake} onkeydown={wake} onwheel={wake} onclick={pet} ondblclick={next} />

{#if styled}
	<div class={['cat', petted ? 'petted' : asleep && 'asleep']} style="--cat: url({pictures[`./${cats[n][0]}.webp`]}); --x: {look.x}; --y: {look.y}; --tail-x: {cats[n][1]}; --tail-y: {cats[n][2]}" aria-hidden="true">
		{#each ['tail', 'iris', 'pupils', 'back', 'body', 'lids'] as part (part)}<i class={part}></i>{/each}
		<b bind:this={cat}></b>
		{#if asleep && !petted}<span>z z z</span>{/if}
	</div>
{/if}
