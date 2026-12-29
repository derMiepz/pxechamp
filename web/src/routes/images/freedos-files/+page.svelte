<script>
	// FreeDOS: the files that it gets, from custom/freedos in the data directory. The image has to be added for it.
	import { data } from '#lib/store.svelte.js';
	import { dos } from '#lib/toolfiles.svelte.js';
	import BackLink from '#lib/BackLink.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import ImageLine from '#lib/ImageLine.svelte';
	import ToolFiles from '#lib/ToolFiles.svelte';

	const image = $derived(data.entries?.find((e) => e.id === 'freedos'));
</script>

<svelte:head><title>FreeDOS · PXEChamp</title></svelte:head>

{#if data.loaded}<BackLink href="/images">Images</BackLink>{/if}
<ToolFiles tool={dos} description="Only machines with BIOS." empty="Drop files here, like a BIOS update and its flash tool for DOS.">
	{#snippet title()}<EntryIcon e={{ id: 'freedos' }} class="text-muted-foreground size-6 shrink-0" /> FreeDOS{/snippet}
	{#snippet top()}{#if image}<ImageLine e={image} class="mb-4" />{/if}{/snippet}
	Start FreeDOS, and you are in the drive with your files. A restart deletes what you write there.
</ToolFiles>
