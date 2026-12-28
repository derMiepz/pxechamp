<script>
	// What has a page of its own, the last part of the page Images. All but FreeDOS is always in the boot menu.
	import { data } from '#lib/store.svelte.js';
	import { drivers, loadDrivers } from '#lib/drivers.svelte.js';
	import { isBusy, progressText } from '#lib/image.js';
	import { dos, shell } from '#lib/toolfiles.svelte.js';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import * as Item from '#lib/components/ui/item/index.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';

	const pages = { 'quick-install': '/install', 'uefi-shell': '/images/uefi-shell' };
	$effect(() => {
		if (!data.entries) return;
		shell.load().catch(() => {});
		dos.load().catch(() => {});
		loadDrivers().catch(() => {});
	});
	const count = (n, what) => (n ? `${n} ${n === 1 ? what : what + 's'}` : '');
	function fact(e) {
		if (e.id === 'quick-install') return e.status === 'pick' ? 'No system yet' : '';
		if (e.id === 'uefi-shell') return count(shell.files?.length, 'file');
		if (!e.enabled) return 'Not added';
		if (isBusy(e)) return progressText(e).split(' · ')[0]; // there is no room for the bytes on a phone
		return !e.version && e.status === 'failed' ? 'Download failed' : count(dos.files?.length, 'file');
	}
	const freedos = $derived(data.entries.find((e) => e.id === 'freedos'));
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
	{#if freedos}{@render row('/images/freedos-files', freedos, fact(freedos))}{/if}
	{@render row('/images/drivers', { id: 'windows-drivers', name: 'Windows drivers' }, count(drivers.packs?.filter((p) => !p.own).length, 'folder'))}
	{@render row('/images/unattended', { id: 'windows-unattended', name: 'Windows Unattended' }, '')}
</Item.Group>
