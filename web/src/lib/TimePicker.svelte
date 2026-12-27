<script>
	import { tick } from 'svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import { cn } from '#lib/utils.js';
	import { formatTime } from '#lib/format.js';
	import ClockIcon from '@lucide/svelte/icons/clock';

	// Time field, value: HH:MM. With a mouse a column for the hours and one for the minutes in
	// steps of 5; on touch devices the native picker, it's made for fingers.
	// Keys: up and down change the time, Tab goes to the other column, Enter and Escape close.
	let { value = $bindable('00:00'), id, class: className } = $props();
	const touch = typeof matchMedia !== 'undefined' && matchMedia('(pointer: coarse)').matches;

	let open = $state(false);
	let content = $state(null);
	const [hour, minute] = $derived(value.split(':'));
	const pad = (n) => String(n).padStart(2, '0');
	const hours = Array.from({ length: 24 }, (_, h) => pad(h));
	// a minute off the steps (04:07) is listed as long as it is the chosen one
	const minutes = $derived([...new Set([...Array.from({ length: 12 }, (_, i) => pad(i * 5)), minute])].sort());
	// in the chosen date format: 04:00 or 4:00 AM, for the hours 04 or 4 AM
	const show = (h, m) => formatTime(new Date(2026, 0, 1, h, m));
	const showHour = (h) => show(h, 0).replace(/\D00/, '');

	const setHour = (h) => (value = `${h}:${minute}`);
	const setMinute = (m) => (value = `${hour}:${m}`);

	const chosen = () => content.querySelectorAll('[aria-checked=true]');
	function onOpenAutoFocus(e) {
		e.preventDefault();
		for (const b of chosen()) b.parentElement.scrollTop = b.offsetTop - (b.parentElement.clientHeight - b.offsetHeight) / 2;
		chosen()[0].focus({ preventScroll: true });
	}
	async function onkeydown(e, list, current, pick) {
		const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
		if (!step && e.key !== 'Enter') return;
		e.preventDefault();
		if (!step) return (open = false);
		const column = e.currentTarget.parentElement;
		pick(list.at((list.indexOf(current) + step) % list.length));
		await tick();
		column.querySelector('[aria-checked=true]').focus();
	}
</script>

{#snippet column(name, list, current, label, pick, onclick)}
	<div role="radiogroup" aria-label={name} class="relative flex h-56 flex-col gap-0.5 overflow-y-auto p-1 [scrollbar-width:none]">
		{#each list as v (v)}
			<Button
				role="radio"
				aria-checked={v === current}
				tabindex={v === current ? 0 : -1}
				variant={v === current ? 'default' : 'ghost'}
				size="sm"
				class="min-w-12 tabular-nums"
				onclick={() => onclick(v)}
				onkeydown={(e) => onkeydown(e, list, current, pick)}>{label(v)}</Button
			>
		{/each}
	</div>
{/snippet}

{#if touch}
	<Input {id} type="time" class={className} bind:value required />
{:else}
	<Popover.Root bind:open>
		<Popover.Trigger
			{id}
			class={cn(
				// looks like the Input next to it; open = focused, like a field being edited
				'border-input dark:bg-input/30 focus-visible:border-ring focus-visible:ring-ring/50 aria-expanded:border-ring aria-expanded:ring-ring/50 flex h-8 w-full min-w-0 cursor-pointer items-center justify-between gap-2 rounded-lg border bg-transparent px-2.5 text-left text-base outline-none transition-colors focus-visible:ring-3 aria-expanded:ring-3 md:text-sm [&_svg]:size-4 [&_svg]:shrink-0',
				className
			)}
		>
			{show(hour, minute)}
			<ClockIcon class="text-muted-foreground" />
		</Popover.Trigger>
		<Popover.Content bind:ref={content} class="w-auto flex-row gap-0 divide-x overflow-hidden p-0" align="end" {onOpenAutoFocus}>
			{@render column('Hour', hours, hour, showHour, setHour, setHour)}
			{@render column('Minute', minutes, minute, (m) => m, setMinute, (m) => {
				setMinute(m);
				open = false;
			})}
		</Popover.Content>
	</Popover.Root>
{/if}
