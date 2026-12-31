<script>
	// Asks for the language of a Windows before it is added.
	// In the dialog Add image, and in one of its own (AddWindows.svelte). onadd({ language })
	// focus: the form gets it, not a button: the Enter that brought it here would click that, too
	import { untrack } from 'svelte';
	import { bytes, languageItems } from '#lib/format.js';
	import SearchSelect from '#lib/SearchSelect.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import PlusIcon from '@lucide/svelte/icons/plus';

	let { e, back = 'Cancel', focus = false, onback, onadd, class: className } = $props();
	// one more: somebody picks it
	let language = $state(untrack(() => (e.enabled ? '' : e.language)));
	const languages = $derived(e.languages.filter((l) => !e.added?.some((a) => a.language === l)));
	function add(ev) {
		ev.preventDefault();
		onadd({ language });
	}
</script>

<form onsubmit={add} tabindex="-1" {@attach (form) => focus && form.focus()} class={['flex min-w-0 flex-col gap-4 outline-none', className]}>
	<Dialog.Description class="-mt-2">{[e.download_size && `${bytes(e.download_size)} download`, e.note].filter(Boolean).join(' · ')}</Dialog.Description>
	<Field.Field>
		<Field.Title>Language</Field.Title>
		<SearchSelect items={languageItems(languages)} value={language} onpick={(l) => (language = l)} aria-label="Language" />
	</Field.Field>
	<p class="text-muted-foreground mt-auto text-xs">
		By adding it you accept Microsoft's <a href="https://www.microsoft.com" target="_blank" rel="noreferrer" class="underline underline-offset-4">licence terms</a>, also when they change.
	</p>
	<Dialog.Footer>
		<Button variant="outline" onclick={onback}>{back}</Button>
		<Button type="submit" disabled={!language}><PlusIcon /> Add</Button>
	</Dialog.Footer>
</form>
