<script>
	// What is always in the boot menu, the last part of the page Images: only what has a page.
	import { data } from '#lib/store.svelte.js';
	import { loadShell, shell } from '#lib/shellfiles.svelte.js';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import * as Item from '#lib/components/ui/item/index.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';

	const pages = { 'quick-install': '/install', 'uefi-shell': '/images/uefi-shell' };
	$effect(() => {
		if (data.entries) loadShell().catch(() => {});
	});
	function fact(e) {
		if (e.id === 'quick-install') return e.status === 'pick' ? 'No system yet' : '';
		const n = shell.files?.length;
		return n ? `${n} ${n === 1 ? 'file' : 'files'}` : '';
	}
</script>

<h2 class="text-muted-foreground mt-6 text-xs font-medium">Built-in</h2>
<!-- -mx-2: the lines and the hover of a row are wider than its text, as in the table -->
<Item.Group class="-mx-2 w-auto gap-0">
	{#each data.entries.filter((e) => pages[e.id]) as e (e.id)}
		<div role="listitem" class="not-last:border-b">
			<Item.Root class="[a]:hover:bg-muted/50 flex-nowrap rounded-none border-0 px-2 focus-visible:ring-inset">
				{#snippet child({ props })}
					<a href={pages[e.id]} {...props}>
						<EntryIcon {e} class="text-muted-foreground size-5 shrink-0" />
						<Item.Content class="min-w-0"><Item.Title>{e.name}</Item.Title></Item.Content>
						<span class="text-muted-foreground shrink-0 text-xs">{fact(e)}</span>
						<ChevronRightIcon class="text-muted-foreground size-4 shrink-0" />
					</a>
				{/snippet}
			</Item.Root>
		</div>
	{/each}
</Item.Group>
