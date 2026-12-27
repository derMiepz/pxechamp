<script>
	// What the GRUB of "Start a broken system" has found on the disks of a machine, to pick one, as large as its screen.
	// The names come from these disks. Its colours are those of the boot menu, whatever the theme.
	import { untrack } from 'svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import { onDisk } from '#lib/format.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';

	// found: of the machine. picked: what somebody has clicked, until GRUB has fetched it: a system, again or cancel
	let { found, picked, onstart, oncancel, onagain } = $props();
	const systems = $derived(found.systems.map((s) => onDisk(s, found.own)));
	const list = $derived(JSON.stringify(found.systems));
	let at = $state(0), box = $state(null);
	const row = () => box.querySelectorAll('[data-row]')[at];
	$effect(() => {
		list;
		untrack(() => (at = 0));
	});
	function mark(i) {
		at = Math.max(0, Math.min(systems.length - 1, i));
		if (box.contains(document.activeElement)) row()?.focus();
	}
	export const focus = () => (row() ?? box.querySelector('button'))?.focus({ preventScroll: true });
	// a key, or the button for it below the screen
	export function press(key) {
		if (picked) return;
		if (key === 'ArrowUp') mark(at - 1);
		else if (key === 'ArrowDown') mark(at + 1);
		else if (key === 'Enter' && systems.length) onstart(found.systems[at]);
		else if (key === 'Escape' && found.seconds) oncancel();
	}
	function onkeydown(ev) {
		if (!['ArrowUp', 'ArrowDown'].includes(ev.key) && !(ev.key === 'Escape' && found.seconds)) return; // Enter clicks what has the focus
		ev.preventDefault();
		press(ev.key);
	}
	const quiet = 'phone:h-11 border-white/25 bg-transparent text-[#ddd] hover:bg-white/10 hover:text-white dark:border-white/25 dark:bg-transparent dark:hover:bg-white/10';
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div bind:this={box} {onkeydown} class="side:py-2 m-auto grid w-full max-w-2xl gap-4 px-3 py-5 text-[#ccc] sm:px-6">
	<h3 class="text-lg font-medium text-white sm:px-3">{systems.length ? 'Found on this machine' : 'No system found on the disks'}</h3>
	{#if systems.length}
		<div class="grid gap-1">
			{#each systems as s, i (i)}
				<!-- the marked one is gold, by the mouse, the keys or a finger -->
				<Button
					data-row
					variant="ghost"
					class={['h-auto min-h-14 touch-manipulation transition-none justify-start gap-3 px-3 py-2 text-left whitespace-normal focus-visible:border-transparent focus-visible:ring-0 disabled:opacity-100', i === at ? 'bg-[#e8b020] text-[#1a1408] hover:bg-[#e8b020] hover:text-[#1a1408] dark:hover:bg-[#e8b020]' : 'text-[#ccc] hover:bg-transparent hover:text-white dark:hover:bg-transparent', picked && i !== at && 'opacity-50!']}
					disabled={!!picked}
					onpointermove={() => (at = i)}
					onfocus={() => (at = i)}
					onclick={() => onstart(found.systems[i])}
				>
					<EntryIcon e={s} class="size-7 shrink-0" />
					<span class="min-w-0 flex-1">
						<span class="block text-base leading-tight wrap-anywhere">{s.name}</span>
						<span class="block text-xs font-normal opacity-80 wrap-anywhere">{s.place}</span>
					</span>
					{#if picked === found.systems[i]}<Spinner class="shrink-0" />
					{:else if found.seconds}<span class="shrink-0 text-sm font-normal tabular-nums">Starts in {found.seconds} s</span>{/if}
				</Button>
			{/each}
		</div>
	{/if}
	<div class="flex flex-wrap items-center gap-x-4 gap-y-2 sm:px-3">
		{#if found.seconds}
			<Button variant="outline" class={quiet} disabled={!!picked} loading={picked === 'cancel'} onclick={oncancel}>Cancel</Button>
		{:else}
			<Button variant="outline" class={quiet} disabled={!!picked} loading={picked === 'again'} onclick={onagain}>Search again</Button>
		{/if}
		<span class="text-xs text-[#aaa]">Encrypted disk? Unlock it at the monitor.</span>
	</div>
</div>
