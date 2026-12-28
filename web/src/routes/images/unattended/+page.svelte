<script>
	// Windows Unattended: answer files of one's own.
	import { api } from '#lib/api.js';
	import { data } from '#lib/store.svelte.js';
	import AnswerFiles from '#lib/AnswerFiles.svelte';
	import BackLink from '#lib/BackLink.svelte';

	let defaults = $state(null);
	const reload = async () => (defaults = await api.get('/install/defaults').catch(() => defaults));
	$effect(() => void reload());
</script>

<svelte:head><title>Windows Unattended · PXEChamp</title></svelte:head>

{#if data.loaded && defaults}
	<BackLink href="/images">Images</BackLink>
	<AnswerFiles files={defaults.answer_files} {reload} />
{/if}
