<script>
	// A row of the image table: icon, name, version, size, last update. An update takes the
	// place of the facts and a bar on the divider, a problem is a triangle next to what
	// went wrong, so all rows are equally high. The name's link covers the row (after:). e: an entry as /api/v1/images has it,
	// or an ISO that is none (images/+page.svelte): it has no page, but an action { label, run } and perhaps a reason.
	import { ago, bytes, dateTime } from '#lib/format.js';
	import { isBusy, percent, progressText, versionText, wasThere } from '#lib/image.js';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import OwnBadge from '#lib/OwnBadge.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Progress } from '#lib/components/ui/progress/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import TrashIcon from '@lucide/svelte/icons/trash-2';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';
	import XIcon from '@lucide/svelte/icons/x';

	let { e, now } = $props();
	const busy = $derived(isBusy(e));
	const facts = $derived(e.iso ? { size: bytes(e.size) } : !busy && e.version ? { version: versionText(e), size: bytes(e.size), updated: e.installed_at && ago(e.installed_at, now) } : {});
	const none = $derived(busy ? '' : '–');
	const updated = $derived(facts.updated ?? (e.downloads && !busy ? 'Never' : none));
	// the second line on a phone, where there are no columns
	const line = $derived.by(() => {
		if (busy) return progressText(e, true);
		if (facts.size) return [facts.version, facts.size, facts.updated && `updated ${facts.updated}`].filter(Boolean).join(' · ');
		return e.downloads ? 'Never downloaded' : '';
	});
	// why the last update or download did not work
	const failure = $derived.by(() => {
		if (e.status === 'failed') return `${wasThere(e) ? 'Update' : 'Download'} failed: ${e.error}`;
		return e.status === 'pending' ? 'Not downloaded' : '';
	});
</script>

{#snippet triangle(text)}
	<Tooltip.Root>
		<Tooltip.Trigger class="text-warning relative z-10 inline-flex shrink-0" aria-label={text}>
			<TriangleAlertIcon class="size-4" />
		</Tooltip.Trigger>
		<Tooltip.Content class="max-w-sm break-words">{text}</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

<Table.Row class="relative max-sm:flex max-sm:min-h-15 max-sm:items-center max-sm:px-2">
	<Table.Cell class="py-2.5 max-sm:min-w-0 max-sm:flex-1 max-sm:p-0 max-sm:py-2.5">
		<div class="flex items-center gap-2.5">
			<EntryIcon {e} class="text-muted-foreground size-5 shrink-0" />
			<div class="min-w-0 max-sm:flex-1">
				<div class="flex items-center gap-1.5">
					{#if e.action}<span class="truncate font-medium" title={e.name}>{e.name}</span>
					{:else}<a href="/images/{e.id}" class="after:ring-ring/50 truncate font-medium outline-none after:absolute after:inset-0 after:rounded-sm focus-visible:after:ring-3 focus-visible:after:ring-inset">{e.name}</a>{/if}
					<OwnBadge {e} />
					{#if e.problem && !busy}{@render triangle(`Not in the menu: ${e.problem}`)}{:else if e.warning && !busy}{@render triangle(e.warning)}
					{:else if e.reason}<TriangleAlertIcon class="text-warning size-4 shrink-0" />{/if}
				</div>
				{#if e.reason}
					<p class="text-muted-foreground text-xs break-words whitespace-normal sm:hidden">{e.reason}</p>
				{:else if line}
					<div class={['text-muted-foreground flex items-center gap-1.5 text-xs tabular-nums sm:hidden', busy && 'tracking-tight']}>
						<p class="truncate">{line}</p>
						{#if failure}{@render triangle(failure)}{/if}
					</div>
				{/if}
			</div>
		</div>
	</Table.Cell>
	{#if e.reason}
		<Table.Cell colspan={3} class="text-muted-foreground py-2.5 break-words whitespace-normal max-sm:hidden">{e.reason}</Table.Cell>
	{:else}
	<!-- the text of an update runs on over the empty cells next to it -->
	<Table.Cell class="text-muted-foreground py-2.5 tabular-nums max-sm:hidden">
		{#if busy}{progressText(e)}{:else}<span class="block truncate">{facts.version ?? none}</span>{/if}
	</Table.Cell>
	<Table.Cell class="text-muted-foreground py-2.5 tabular-nums max-sm:hidden">{facts.size ?? none}</Table.Cell>
	<Table.Cell class="text-muted-foreground py-2.5 tabular-nums max-sm:hidden">
		<div class="flex items-center gap-1.5">
			<!-- above the name's link for its title, so it is the same link once more -->
			{#if facts.updated}<a href="/images/{e.id}" title={dateTime(e.installed_at)} tabindex="-1" class="relative z-10">{updated}</a>{:else}{updated}{/if}
			{#if failure}{@render triangle(failure)}{/if}
		</div>
	</Table.Cell>
	{/if}
	<Table.Cell class="py-2.5 max-sm:p-0">
		{#if e.action}
			{@const Icon = e.action.label === 'Cancel' ? XIcon : TrashIcon}
			<!-- as wide as the arrow of the others, and the row as high -->
			<Button variant="ghost" size="icon-sm" class="-mx-1.5 -my-1 flex max-sm:-mr-2 max-sm:ml-0 max-sm:my-0 max-sm:size-11" title={e.action.label} aria-label="{e.action.label} {e.name}" onclick={e.action.run}><Icon /></Button>
		{:else}
			<ChevronRightIcon class="text-muted-foreground size-4" />
		{/if}
		{#if percent(e) != null}
			<Progress value={percent(e)} class="absolute inset-x-0 -bottom-px h-0.5 w-auto rounded-none" aria-label="{e.name}: update" />
		{/if}
	</Table.Cell>
</Table.Row>
