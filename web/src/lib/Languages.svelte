<script>
	// The languages of a Windows on its page. e: an entry as /api/v1/images has it
	import { api } from '#lib/api.js';
	import { bytes } from '#lib/format.js';
	import { isBusy, percent, progressText } from '#lib/image.js';
	import { data, run } from '#lib/store.svelte.js';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Progress } from '#lib/components/ui/progress/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	let { e } = $props();
	const several = $derived(e.added?.length > 1);
	const facts = (l) => (isBusy(l) ? progressText(l, true) : l.version ? `${l.version} · ${bytes(l.size)}` : l.status === 'failed' ? '' : 'Not downloaded');

	let removing = $state(null); // stays while the question fades out
	let asking = $state(false);
	let question = $state(''); // as it was at the click
	function askRemove(l) {
		removing = l;
		question = `Takes it out of the boot menu${isBusy(l) ? ', stops the download' : ''} and deletes its files${l.size ? ` (${bytes(l.size)})` : ''}. You can add it again.`;
		asking = true;
	}
	const remove = () => run(() => api.put(`/entries/${e.id}`, { remove_language: removing.language }), `${removing.name} deleted`);
</script>

<Card.Root>
	<Card.Header>
		<Card.Title>Languages</Card.Title>
		{#if e.added?.length < e.languages.length}
			<Card.Action><Button variant="outline" onclick={() => (data.adding = e)}><PlusIcon /> Add language</Button></Card.Action>
		{/if}
	</Card.Header>
	<Card.Content>
		<Item.Group class="gap-0">
			{#each e.added ?? [] as l (l.id)}
				<Item.Root role="listitem" class="relative min-h-15 flex-nowrap rounded-none border-x-0 border-t-0 px-0 py-2 last:border-b-0 not-last:border-b-border">
					<Item.Content class="min-w-0">
						<Item.Title>{l.name}</Item.Title>
						{#if facts(l)}<Item.Description class="truncate text-xs tabular-nums">{facts(l)}</Item.Description>{/if}
						{#if l.status === 'failed'}
							<p class="text-destructive text-xs break-words">{l.version ? 'Update failed, the old version stays' : 'Download failed'}: {l.error}</p>
						{/if}
					</Item.Content>
					{#if several}
						<Button variant="ghost" size="icon-sm" class="max-sm:-mr-2 max-sm:size-11" aria-label="Delete {l.name}" title="Delete" onclick={() => askRemove(l)}><TrashIcon /></Button>
					{/if}
					{#if percent(l) != null}
						<Progress value={percent(l)} class="absolute inset-x-0 -bottom-px h-0.5 w-auto rounded-none" aria-label="{l.name}: update" />
					{/if}
				</Item.Root>
			{/each}
		</Item.Group>
	</Card.Content>
</Card.Root>
<ConfirmDialog bind:open={asking} title="Delete {removing?.name}?" onconfirm={remove}>{question}</ConfirmDialog>
