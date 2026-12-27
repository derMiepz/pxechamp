<script>
	// "machine → image" with an icon: how high and how thin a → is depends on the font
	import ArrowRightIcon from '@lucide/svelte/icons/arrow-right';

	let { machine, image, variant } = $props();
</script>

{machine} <ArrowRightIcon class="inline size-[1em] align-[-0.125em]" /><span class="sr-only">to</span> {image}{#if variant}{' '}<span class="text-muted-foreground">· {variant}</span>{/if}
