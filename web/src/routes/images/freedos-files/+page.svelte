<script>
	// FreeDOS: the files that it gets, from custom/freedos in the data directory. The image has to be added for it.
	import { addImage, data } from '#lib/store.svelte.js';
	import { bytes } from '#lib/format.js';
	import { isBusy, progressText } from '#lib/image.js';
	import { dos } from '#lib/toolfiles.svelte.js';
	import BackLink from '#lib/BackLink.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import ToolFiles from '#lib/ToolFiles.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import PlusIcon from '@lucide/svelte/icons/plus';

	const image = $derived(data.entries?.find((e) => e.id === 'freedos'));
</script>

<svelte:head><title>FreeDOS · PXEChamp</title></svelte:head>

{#if data.loaded}<BackLink href="/images">Images</BackLink>{/if}
<ToolFiles tool={dos} description="Only machines with BIOS." empty="Drop files here, like a BIOS update and its flash tool for DOS.">
	{#snippet title()}<EntryIcon e={{ id: 'freedos' }} class="text-muted-foreground size-6 shrink-0" /> FreeDOS{/snippet}
	{#snippet top()}
		{#if image && !image.enabled}
			<div class="mb-4 flex flex-wrap items-center gap-x-3 gap-y-2 text-sm">
				<Button variant="outline" class="max-sm:h-11" onclick={() => addImage(image)}><PlusIcon /> Add FreeDOS</Button>
				<span class="text-muted-foreground">Not in the boot menu yet · {bytes(image.download_size)} download</span>
			</div>
		{:else if image && isBusy(image)}
			<p class="text-muted-foreground mb-4 text-sm">{progressText(image)}</p>
		{:else if image && !image.version && image.status === 'failed'}
			<p class="mb-4 text-sm break-words"><a href="/images/freedos" class="text-destructive underline underline-offset-4">Download failed</a></p>
		{/if}
	{/snippet}
	Start FreeDOS, and you are in the drive with your files. A restart deletes what you write there.
</ToolFiles>
