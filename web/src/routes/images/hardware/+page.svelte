<script>
	// Hardware scan and Hardware test: what each does, Add, and the way to its page.
	import { addImage, data } from '#lib/store.svelte.js';
	import { bytes } from '#lib/format.js';
	import { isBusy, progressText } from '#lib/image.js';
	import BackLink from '#lib/BackLink.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import PlusIcon from '@lucide/svelte/icons/plus';

	const texts = {
		hwinfo: 'Takes inventory: saves CPU, RAM, disks and more on the page of the machine.',
		hwtest: 'Does the scan, then tests CPU and RAM under full load and checks the disks.'
	};
	const images = $derived(data.entries.filter((e) => texts[e.id]));
	function status(e) {
		if (!e.enabled) return ['Not in the boot menu yet', e.download_size && `${bytes(e.download_size)} download`].filter(Boolean).join(' · ');
		if (isBusy(e)) return progressText(e);
		if (e.version) return 'In the boot menu';
		return e.status === 'failed' ? 'Download failed' : 'Not downloaded';
	}
</script>

<svelte:head><title>Hardware · PXEChamp</title></svelte:head>

{#if data.loaded}
	<BackLink href="/images">Images</BackLink>

	<Card.Root>
		<Card.Header>
			<Card.Title class="flex items-center gap-2 text-xl"><EntryIcon e={{ id: 'hardware' }} class="text-muted-foreground size-6 shrink-0" /> Hardware</Card.Title>
		</Card.Header>
		<Card.Content class="divide-y text-sm">
			{#each images as e (e.id)}
				<section class="py-4 first:pt-0 last:pb-0">
					<h2 class="font-medium">{e.name}</h2>
					<p class="text-muted-foreground">{texts[e.id]}</p>
					<div class="mt-3 flex flex-wrap items-center gap-x-3 gap-y-2">
						{#if e.enabled}
							<Button variant="outline" class="max-sm:h-11" href="/images/{e.id}" aria-label="Open {e.name}">Open</Button>
						{:else}
							<Button variant="outline" class="max-sm:h-11" onclick={() => addImage(e)}><PlusIcon /> Add {e.name}</Button>
						{/if}
						<span class={e.status === 'failed' && !e.version ? 'text-destructive' : 'text-muted-foreground'}>{status(e)}</span>
					</div>
				</section>
			{/each}
		</Card.Content>
	</Card.Root>
{/if}
