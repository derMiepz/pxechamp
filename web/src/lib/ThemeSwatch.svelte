<script>
	// A theme's colors in a dot: its background with its primary in the middle, for the current
	// mode. In the theme pickers of the settings and the theme test page.
	// theme: an entry of allThemes (prefs.svelte.js), one of the user has no colors here
	import { mode } from 'mode-watcher';
	import PaletteIcon from '@lucide/svelte/icons/palette';
	let { theme } = $props();
	const colors = $derived(mode.current === 'dark' ? theme.dark : theme.light);
</script>

{#if colors}
	<span
		class="flex size-3.5 shrink-0 items-center justify-center rounded-full ring-1 ring-foreground/20"
		style:background={colors[0]}
	>
		<span class="size-1.5 rounded-full" style:background={colors[1]}></span>
	</span>
{:else}
	<PaletteIcon class="size-3.5 shrink-0" />
{/if}
