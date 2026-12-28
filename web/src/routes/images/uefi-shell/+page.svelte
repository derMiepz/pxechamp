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
	import PackageOpenIcon from '@lucide/svelte/icons/package-open';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import TrashIcon from '@lucide/svelte/icons/trash-2';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	// again after each event of the images: somebody else may have added one
	$effect(() => {
		if (data.entries) loadShell().catch(() => {});
	});

	let input = $state(), deleting = $state(false), file = $state(null);
	const remove = () => run(async () => (await api.del(`/uefi-shell/${encodeURIComponent(file.name)}`), await loadShell()), `${file.name} deleted`);
	let unpacking = $state(false), archive = $state({ files: [], left: [] }); // what comes out of the file
	const path = (f) => `/uefi-shell/${encodeURIComponent(f.name)}/unpack`;
	const askUnpack = (f) => run(async () => ((archive = await api.get(path(f))), (file = f), (unpacking = true)));
	const unpack = () => run(async () => (await api.post(path(file)), await loadShell()), `${file.name} unpacked`);
	const plain = $derived(shell.files?.filter((f) => !f.folder) ?? []);
	let deletingAll = $state(false), all = $state({}); // as it was when the question came
	const askAll = () => ((all = { files: plain.length, size: plain.reduce((n, f) => n + f.size, 0) }), (deletingAll = true));
	const removeAll = () => run(async () => (await api.del('/uefi-shell'), await loadShell()), 'All files deleted');
	const canUnpack = (f) => !f.folder && !f.problem && /\.(zip|tar|tar\.gz|tgz)$/i.test(f.name);
	const isArchive = (f) => !f.folder && !f.problem && /\.(7z|rar|cab|gz|xz|txz|bz2|tbz2?|zst|tzst)$/i.test(f.name);
	const packed = (f) => (canUnpack(f) ? 'The shell cannot open archives' : isArchive(f) && 'Unpack it yourself, only ZIP and TAR work here');
	const isNsh = (f) => /^startup\.nsh$/i.test(f.name);
	const nsh = 'Runs by itself on every machine that opens the shell';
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
									{[!f.folder && bytes(f.size), f.problem || packed(f), isNsh(f) && nsh].filter(Boolean).join(' · ')}
								</Item.Description>
							</Item.Content>
							{#if canUnpack(f)}<Button variant="outline" size="sm" class="max-sm:h-11" onclick={() => askUnpack(f)}>Unpack</Button>{/if}
							{#if !f.folder}
								<Button variant="ghost" size="icon" class="max-sm:size-11" title="Delete" aria-label="Delete {f.name}" onclick={() => ((file = f), (deleting = true))}><TrashIcon /></Button>
							{/if}
						</Item.Root>
					{/each}
				</Item.Group>
				{#if plain.length > 1}<Button variant="outline" size="sm" class="mt-3 max-sm:h-11" onclick={askAll}><TrashIcon /> Delete all files</Button>{/if}
				<p class="text-muted-foreground mt-3 text-sm">In the shell, type <code class="text-foreground font-mono">fs0:</code> and Enter, then <code class="text-foreground font-mono break-words">{program}</code>. Wrong drive? <code class="text-foreground font-mono">map -r</code> lists them, yours has <code class="text-foreground font-mono">http://</code> in it.</p>
			{:else}
				<p class="text-muted-foreground rounded-lg border border-dashed px-4 py-10 text-center text-sm">Drop files here, like a BIOS update and its flash tool.</p>
			{/if}
		</Card.Content>
	</Card.Root>

	<FileDrop text="Drop the files here" onfiles={addFiles} />
	<ConfirmDialog bind:open={deleting} title="Delete {file?.name}?" onconfirm={remove}>Deletes it from the server.</ConfirmDialog>
	<ConfirmDialog bind:open={deletingAll} title="Delete all {all.files} files?" onconfirm={removeAll}>Deletes {bytes(all.size)} from the server.</ConfirmDialog>
	<ConfirmDialog bind:open={unpacking} title="Unpack {file?.name}?" confirm="Unpack" keep="Not now" variant="default" Icon={PackageOpenIcon} onconfirm={unpack}>
		<ul class="grid max-h-[45vh] gap-1 overflow-y-auto pr-3">
			{#each archive.files as f (f.name)}
				<li class="flex items-baseline justify-between gap-3">
					<span class="min-w-0"><span class="text-foreground font-mono break-all">{f.name}</span>{#if isNsh(f)}<span class="text-warning block text-xs">{nsh}</span>{/if}</span>
					<span class="shrink-0 text-xs">{bytes(f.size)}</span>
				</li>
			{/each}
			{#if archive.left.length}<li class="mt-2 text-xs break-words">Left out, the shell cannot take them: {archive.left.join(', ')}</li>{/if}
		</ul>
	</ConfirmDialog>
{/if}
