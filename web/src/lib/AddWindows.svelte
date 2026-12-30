<script>
	// What a Windows needs before it is added: its language, and once a yes to the licence terms of Microsoft.
	import { addImage, data } from '#lib/store.svelte.js';
	import { bytes, languageItems } from '#lib/format.js';
	import SearchSelect from '#lib/SearchSelect.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import PlusIcon from '@lucide/svelte/icons/plus';

	let e = $state(null); // stays while the dialog fades out, then the dialog goes: a new one lies above that of Add image
	let language = $state(''), agreed = $state(false);
	$effect(() => {
		if (!data.adding) return;
		e = data.adding;
		language = e.language;
		agreed = false;
	});
	function add(ev) {
		ev.preventDefault();
		// the list may be a new one since the dialog opened
		addImage(data.entries.find((x) => x.id === e.id) ?? e, { language, terms: agreed });
		data.adding = null;
	}
</script>

{#if e}
	<Dialog.Root bind:open={() => !!data.adding, (open) => open || (data.adding = null)} onOpenChangeComplete={(open) => open || (e = null)}>
		<Dialog.Content class="sm:max-w-md">
			<form onsubmit={add} class="grid min-w-0 gap-4">
				<Dialog.Header>
					<Dialog.Title>Add {e.name}</Dialog.Title>
					<Dialog.Description>{[e.download_size && `${bytes(e.download_size)} download`, e.note].filter(Boolean).join(' · ')}</Dialog.Description>
				</Dialog.Header>
				<Field.Field>
					<Field.Title>Language</Field.Title>
					<SearchSelect items={languageItems(e.languages)} value={language} onpick={(l) => (language = l)} aria-label="Language" />
				</Field.Field>
				{#if e.terms}
					<Field.Field orientation="horizontal">
						<Checkbox id="terms" bind:checked={agreed} />
						<Field.Content>
							<Field.Label for="terms" class="font-normal">I accept Microsoft's licence terms for {e.name}, also when they change.</Field.Label>
							<Field.Description>You find them at <a href="https://www.microsoft.com" target="_blank" rel="noreferrer">microsoft.com</a>. Unattended accepts them in Windows Setup for you.</Field.Description>
						</Field.Content>
					</Field.Field>
				{/if}
				<Dialog.Footer>
					<Button variant="outline" onclick={() => (data.adding = null)}>Cancel</Button>
					<Button type="submit" disabled={e.terms && !agreed}><PlusIcon /> Add</Button>
				</Dialog.Footer>
			</form>
		</Dialog.Content>
	</Dialog.Root>
{/if}
