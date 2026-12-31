<script>
	// Windows: how Unattended works and its defaults, drivers, and answer files of one's own.
	import { api } from '#lib/api.js';
	import { data } from '#lib/store.svelte.js';
	import AnswerFiles from '#lib/AnswerFiles.svelte';
	import BackLink from '#lib/BackLink.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import WindowsDefaults from '#lib/WindowsDefaults.svelte';
	import WindowsDrivers from '#lib/WindowsDrivers.svelte';
	import WindowsNoTPM from '#lib/WindowsNoTPM.svelte';

	let defaults = $state(null);
	const reload = async () => (defaults = await api.get('/install/defaults').catch(() => defaults));
	$effect(() => void reload());
</script>

<svelte:head><title>Windows · PXEChamp</title></svelte:head>

{#if data.loaded && defaults}
	<BackLink href="/images">Images</BackLink>
	<Card.Root>
		<Card.Header>
			<Card.Title class="flex items-center gap-2 text-xl"><EntryIcon e={{ id: 'windows' }} class="text-muted-foreground size-6 shrink-0" /> Windows</Card.Title>
		</Card.Header>
		<Card.Content class="grid gap-2 text-sm">
			<h2 class="font-medium">Unattended</h2>
			<ol class="text-muted-foreground list-decimal space-y-1 pl-5">
				<li>Start a Windows with <b class="text-foreground font-medium">Unattended</b>, from the boot menu or as next boot.</li>
				<li>Open the machine under <a href="/" class="text-foreground underline underline-offset-4">Machines</a> and answer the questions.</li>
				<li>Your own answer file? Pick it there as <b class="text-foreground font-medium">Answer file</b>.</li>
			</ol>
		</Card.Content>
	</Card.Root>
	<WindowsDefaults saved={defaults.windows} zones={defaults.zones} {reload} />
	<WindowsNoTPM />
	<WindowsDrivers />
	<AnswerFiles files={defaults.answer_files} {reload} />
{/if}
