<script>
	// Asks for the language of a Windows before it is added, or for one more, where there is no dialog Add image: on the page of an image.
	import { addImage, data } from '#lib/store.svelte.js';
	import WindowsChoice from '#lib/WindowsChoice.svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';

	let e = $state(null); // stays while the dialog fades out
	$effect(() => {
		if (data.adding) e = data.adding;
	});
	function add(answers) {
		// the list may be a new one since the dialog opened
		addImage(data.entries.find((x) => x.id === e.id) ?? e, answers);
		data.adding = null;
	}
</script>

{#if e}
	<Dialog.Root bind:open={() => !!data.adding, (open) => open || (data.adding = null)} onOpenChangeComplete={(open) => open || (e = null)}>
		<Dialog.Content class="sm:max-w-md">
			<Dialog.Header><Dialog.Title>Add {e.enabled ? 'language' : e.name}</Dialog.Title></Dialog.Header>
			<WindowsChoice {e} onback={() => (data.adding = null)} onadd={add} />
		</Dialog.Content>
	</Dialog.Root>
{/if}
