<script>
	// What a Windows needs before it is added: its language, and once a yes to the licence terms of Microsoft.
	// In the dialog Add image, and in one of its own (AddWindows.svelte). onadd({ language, terms })
	// focus: the form gets it, not a button: the Enter that brought it here would click that, too
	import { untrack } from 'svelte';
	import { bytes, languageItems } from '#lib/format.js';
	import SearchSelect from '#lib/SearchSelect.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import PlusIcon from '@lucide/svelte/icons/plus';

	let { e, back = 'Cancel', focus = false, onback, onadd, class: className } = $props();
	let language = $state(untrack(() => e.language)), agreed = $state(false);
	function add(ev) {
		ev.preventDefault();
		onadd({ language, terms: agreed });
	}
</script>

<form onsubmit={add} tabindex="-1" {@attach (form) => focus && form.focus()} class={['flex min-w-0 flex-col gap-4 outline-none', className]}>
	<Dialog.Description class="-mt-2">{[e.download_size && `${bytes(e.download_size)} download`, e.note].filter(Boolean).join(' · ')}</Dialog.Description>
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
	<Dialog.Footer class="mt-auto">
		<Button variant="outline" onclick={onback}>{back}</Button>
		<Button type="submit" disabled={e.terms && !agreed}><PlusIcon /> Add</Button>
	</Dialog.Footer>
</form>
