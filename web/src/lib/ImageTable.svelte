<script>
	// The table of the images page: one header, a group of rows per category, so that the columns
	// line up across all of them. Below sm the rows stack and there is no header.
	// groups: [category, entries] pairs
	import ImageRow from '#lib/ImageRow.svelte';
	import * as Table from '#lib/components/ui/table/index.js';

	let { groups, now } = $props();
</script>

<!-- -mx-2: a row's hover is wider than its text; mb-px: room for the bar of the last row -->
<div class="-mx-2">
	<Table.Root class="mb-px table-fixed max-sm:block">
		<Table.Header class="max-sm:hidden">
			<Table.Row class="hover:bg-transparent">
				<Table.Head>Image</Table.Head>
				<Table.Head class="w-32 lg:w-52">Version</Table.Head>
				<Table.Head class="w-24 lg:w-28">Size</Table.Head>
				<Table.Head class="w-28 lg:w-32">Updated</Table.Head>
				<Table.Head class="w-8"><span class="sr-only">Open</span></Table.Head>
			</Table.Row>
		</Table.Header>
		{#each groups as [category, entries] (category)}
			<Table.Body class="max-sm:block">
				{#if category}
					<Table.Row class="border-0 hover:bg-transparent max-sm:block">
						<Table.Head scope="rowgroup" class="text-muted-foreground h-auto pt-4 pb-1 text-xs capitalize max-sm:block">{category}</Table.Head>
					</Table.Row>
				{/if}
				{#each entries as e (e.id)}
					<ImageRow {e} {now} />
				{/each}
			</Table.Body>
		{/each}
	</Table.Root>
</div>
