<script>
	// From the moment an image is loaded until its first screen, next to how long that took the last time (awaitJSON in clients.go)
	import { onMount, untrack } from 'svelte';
	import { Progress } from '#lib/components/ui/progress/index.js';

	let { loaded, usual, windows = false } = $props();
	let now = $state(Date.now()), from = $state(Infinity);
	$effect.pre(() => {
		from = Math.min(untrack(() => from), Date.now() - loaded); // an answer that came late does not turn it back
	});
	onMount(() => {
		const timer = setInterval(() => (now = Date.now()), 250);
		return () => clearInterval(timer);
	});
	const gone = $derived(Math.max(0, now - from));
	const s = (ms) => `${Math.max(1, Math.round(ms / 1000))} s`;
</script>

<div class="grid w-80 min-w-0 gap-2">
	<p>Loaded. {windows ? 'Windows' : 'Linux'} starts<span aria-hidden="true" class="tabular-nums">, {s(gone)} {gone > usual ? `(usually ${s(usual)})` : `of about ${s(usual)}`}</span></p>
	<Progress value={Math.min(95, (95 * gone) / usual)} class="[&>div]:duration-250 [&>div]:ease-linear motion-reduce:[&>div]:transition-none" aria-label="Start" />
</div>
