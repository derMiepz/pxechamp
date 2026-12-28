<script>
	// What is always in the boot menu, the last part of the page Images: only what has a page.
	import { data } from '#lib/store.svelte.js';
	import { drivers, loadDrivers } from '#lib/drivers.svelte.js';
	import { loadShell, shell } from '#lib/shellfiles.svelte.js';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import * as Item from '#lib/components/ui/item/index.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';

	const pages = { 'quick-install': '/install', 'uefi-shell': '/images/uefi-shell' };
	$effect(() => {
		if (!data.entries) return;
		loadShell().catch(() => {});
		loadDrivers().catch(() => {});
	});
	const count = (n, what) => (n ? `${n} ${n === 1 ? what : what + 's'}` : '');
	function fact(e) {
		if (e.id === 'quick-install') return e.status === 'pick' ? 'No system yet' : '';
		return count(shell.files?.length, 'file');
	}
</script>

{#snippet row(href, e, fact)}
	<div role="listitem" class="not-last:border-b">
		<Item.Root class="[a]:hover:bg-muted/50 flex-nowrap rounded-none border-0 px-2 focus-visible:ring-inset">
			{#snippet child({ props })}
				<a {href} {...props}>
					<EntryIcon {e} class="text-muted-foreground size-5 shrink-0" />
					<Item.Content class="min-w-0"><Item.Title>{e.name}</Item.Title></Item.Content>
					<span class="text-muted-foreground shrink-0 text-xs">{fact}</span>
					<ChevronRightIcon class="text-muted-foreground size-4 shrink-0" />
				</a>
			{/snippet}
		</Item.Root>
	</div>
{/snippet}

<h2 class="text-muted-foreground mt-6 text-xs font-medium">Built-in</h2>
<!-- -mx-2: the lines and the hover of a row are wider than its text, as in the table -->
<Item.Group class="-mx-2 w-auto gap-0">
	{#each data.entries.filter((e) => pages[e.id]) as e (e.id)}{@render row(pages[e.id], e, fact(e))}{/each}
	{@render row('/images/drivers', { id: 'windows-drivers', name: 'Windows drivers' }, count(drivers.packs?.filter((p) => !p.own).length, 'folder'))}
	{@render row('/images/unattended', { id: 'windows-unattended', name: 'Windows Unattended' }, '')}
</Item.Group>
