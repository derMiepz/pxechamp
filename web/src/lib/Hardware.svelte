<script>
	// What is in a machine, as the hardware test, Quick install or the image hwinfo read it. null: nothing did yet
	import { toast } from 'svelte-sonner';
	import { copy } from '#lib/copy.js';
	import { dateTime } from '#lib/format.js';
	import { data } from '#lib/store.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import CopyIcon from '@lucide/svelte/icons/copy';

	let { hardware, name } = $props();
	const groups = $derived(Object.entries(Object.groupBy(hardware?.rows ?? [], (r) => r.label)));
	const reader = $derived(data.entries.find((e) => e.id === 'hwinfo')?.name);
	const text = $derived([name, ...groups.flatMap(([label, rows]) => rows.map((r) => `${label}: ${r.value}`))].join('\n'));
</script>

<Card.Root>
	<Card.Header>
		<Card.Title>Hardware</Card.Title>
		<Card.Description>{hardware ? dateTime(hardware.at) : `Start ${reader} once to see it.`}</Card.Description>
		{#if hardware}<Card.Action>
			<Button variant="outline" size="sm" class="phone:h-11" onclick={() => (copy(text) ? toast.success('Copied') : toast.error('The browser did not copy it'))}><CopyIcon /> Copy</Button>
		</Card.Action>{/if}
	</Card.Header>
	{#if hardware}<Card.Content>
		<dl class="divide-y text-sm">
			{#each groups as [label, rows] (label)}
				<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
					<dt class="text-muted-foreground">{label}</dt>
					<dd class="min-w-0 space-y-0.5 break-words">
						{#each rows as r, i (i)}<p>{r.value}</p>{/each}
					</dd>
				</div>
			{/each}
		</dl>
	</Card.Content>{/if}
</Card.Root>
