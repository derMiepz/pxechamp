<script>
	// Hardware scan and Hardware test: what each does, and Add.
	import { data } from '#lib/store.svelte.js';
	import BackLink from '#lib/BackLink.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import ImageLine from '#lib/ImageLine.svelte';
	import * as Card from '#lib/components/ui/card/index.js';

	const texts = {
		hwinfo: 'Takes inventory: saves CPU, RAM, disks and more on the page of the machine.',
		hwtest: 'Does the scan, then tests CPU and RAM under full load and checks the disks.'
	};
	const images = $derived(data.entries.filter((e) => texts[e.id]));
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
					<ImageLine {e} class="mt-3" />
				</section>
			{/each}
		</Card.Content>
	</Card.Root>
{/if}
