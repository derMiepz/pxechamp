<script>
	// An earlier start of a machine in its history. With a log a click opens it.
	import { api } from '#lib/api.js';
	import { dateTime } from '#lib/format.js';
	import * as Collapsible from '#lib/components/ui/collapsible/index.js';
	import LogLines from '#lib/LogLines.svelte';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';

	let { mac, boot } = $props();
	const results = { broken: 'Boot failed', skipped: 'Skipped', installed: 'Installed', scripts: 'Output of the post-install scripts' }; // the others say nothing new
	const bad = $derived(['broken', 'skipped'].includes(boot.result));
	let open = $state(false), lines = $state(null), error = $state('');

	async function show(now) {
		open = now;
		if (!now || lines) return;
		try {
			lines = await api.get(`/v1/machines/${mac}/logs/${boot.log}`);
			error = '';
		} catch (e) {
			error = e.message;
		}
	}
</script>

{#snippet what()}
	<span class="grid min-w-0 flex-1 gap-x-4 gap-y-0.5 sm:grid-cols-[9rem_1fr]">
		<span class="text-muted-foreground">{dateTime(boot.at)}</span>
		<span class="min-w-0 break-words">
			{boot.label || 'No image started'}
			{#if results[boot.result]}<span class="{bad ? 'text-destructive' : 'text-muted-foreground'} block">{results[boot.result]}</span>{/if}
		</span>
	</span>
{/snippet}

{#if boot.log}
	<Collapsible.Root bind:open={() => open, show}>
		<Collapsible.Trigger class="focus-visible:ring-ring/50 phone:min-h-11 flex w-full cursor-pointer items-start gap-3 rounded-md py-2.5 text-left outline-none select-none focus-visible:ring-3">
			{@render what()}
			<ChevronDownIcon class="mt-0.5 size-4 shrink-0 transition-transform {open ? 'rotate-180' : ''}" />
		</Collapsible.Trigger>
		<Collapsible.Content class="pb-3">
			{#if lines}<LogLines {lines} />{:else if error}<p role="status" class="text-destructive">{error}</p>{/if}
		</Collapsible.Content>
	</Collapsible.Root>
{:else}
	<div class="flex py-2.5 pr-7">{@render what()}</div>
{/if}
