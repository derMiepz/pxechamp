<script>
	// Windows Unattended: its defaults, and answer files of one's own.
	import { api } from '#lib/api.js';
	import { data } from '#lib/store.svelte.js';
	import AnswerFiles from '#lib/AnswerFiles.svelte';
	import BackLink from '#lib/BackLink.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import WindowsDefaults from '#lib/WindowsDefaults.svelte';

	let defaults = $state(null);
	const reload = async () => (defaults = await api.get('/install/defaults').catch(() => defaults));
	$effect(() => void reload());
</script>

<svelte:head><title>Windows Unattended · PXEChamp</title></svelte:head>

{#if data.loaded && defaults}
	<BackLink href="/images">Images</BackLink>
	<h1 class="flex items-center gap-2 text-xl font-medium"><EntryIcon e={{ id: 'windows-unattended' }} class="text-muted-foreground size-6 shrink-0" /> Windows Unattended</h1>
	<WindowsDefaults saved={defaults.windows} {reload} />
	<AnswerFiles files={defaults.answer_files} {reload} />
{/if}
