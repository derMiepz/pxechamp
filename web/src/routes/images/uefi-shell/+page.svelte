<script>
	// The UEFI Shell: the files that it gets, from custom/uefi-shell in the data directory.
	import { api } from '#lib/api.js';
	import { data, run } from '#lib/store.svelte.js';
	import { bytes } from '#lib/format.js';
	import { addFiles, cancelUpload, loadShell, shell, uploads } from '#lib/shellfiles.svelte.js';
	import BackLink from '#lib/BackLink.svelte';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import FileDrop from '#lib/FileDrop.svelte';
	import UploadRow from '#lib/UploadRow.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import FileIcon from '@lucide/svelte/icons/file';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import TrashIcon from '@lucide/svelte/icons/trash-2';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	// again after each event of the images: somebody else may have added one
	$effect(() => {
		if (data.entries) loadShell().catch(() => {});
	});

	let input = $state(), deleting = $state(false), file = $state(null);
	const remove = () => run(async () => (await api.del(`/uefi-shell/${encodeURIComponent(file.name)}`), await loadShell()), `${file.name} deleted`);
	const program = $derived(shell.files?.find((f) => !f.problem && /\.efi$/i.test(f.name))?.name ?? 'NAME.efi');
</script>

<svelte:head><title>UEFI Shell · PXEChamp</title></svelte:head>

{#if data.loaded && shell.files}
	<BackLink href="/images">Images</BackLink>

	<Card.Root>
		<Card.Header>
			<Card.Title class="flex min-w-0 items-center gap-2 text-xl"><EntryIcon e={{ id: 'uefi-shell' }} class="text-muted-foreground size-6 shrink-0" /> UEFI Shell</Card.Title>
			<Card.Description>Secure Boot has to be off.</Card.Description>
			<Card.Action><Button class="max-sm:h-11" onclick={() => input.click()}><PlusIcon /> Add files</Button></Card.Action>
		</Card.Header>
		<Card.Content>
			<input type="file" multiple hidden bind:this={input} onchange={(ev) => (addFiles([...ev.target.files]), (ev.target.value = ''))} />
			{#if uploads.length || shell.files.length}
				<Item.Group class="gap-0">
					{#each uploads as u, n (u.name)}<UploadRow {u} waiting={n > 0} Icon={FileIcon} oncancel={cancelUpload} />{/each}
					{#each shell.files.filter((f) => !uploads.some((u) => u.name === f.name)) as f (f.name)}
						<Item.Root role="listitem" class="flex-nowrap rounded-none px-0 not-last:border-b-border">
							{#if f.problem}<TriangleAlertIcon class="text-warning size-5 shrink-0" />{:else}<FileIcon class="text-muted-foreground size-5 shrink-0" />{/if}
							<Item.Content class="min-w-0">
								<Item.Title class="w-full"><span class="min-w-0 font-mono break-all">{f.name}</span></Item.Title>
								<Item.Description class="line-clamp-none text-xs">
									{[!f.folder && bytes(f.size), f.problem, /^startup\.nsh$/i.test(f.name) && 'Runs by itself on every machine that opens the shell'].filter(Boolean).join(' · ')}
								</Item.Description>
							</Item.Content>
							{#if !f.folder}
								<Button variant="ghost" size="icon" class="max-sm:size-11" title="Delete" aria-label="Delete {f.name}" onclick={() => ((file = f), (deleting = true))}><TrashIcon /></Button>
							{/if}
						</Item.Root>
					{/each}
				</Item.Group>
				<p class="text-muted-foreground mt-3 text-sm">In the shell, type <code class="text-foreground font-mono">fs0:</code> and Enter, then <code class="text-foreground font-mono break-words">{program}</code>. Wrong drive? <code class="text-foreground font-mono">map -r</code> lists them, yours has <code class="text-foreground font-mono">http://</code> in it.</p>
			{:else}
				<p class="text-muted-foreground rounded-lg border border-dashed px-4 py-10 text-center text-sm">Drop files here, like a BIOS update and its flash tool.</p>
			{/if}
		</Card.Content>
	</Card.Root>

	<FileDrop text="Drop the files here" onfiles={addFiles} />
	<ConfirmDialog bind:open={deleting} title="Delete {file?.name}?" onconfirm={remove}>Deletes it from the server.</ConfirmDialog>
{/if}
