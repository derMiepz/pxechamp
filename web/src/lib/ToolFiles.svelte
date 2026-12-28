<script>
	// The files that a tool gets when it starts (toolfiles.svelte.js), as a card: they come by a click or dropped on the page.
	// title: of the card. top: above the files. empty: what to drop. children: what to do with the files in the tool
	import { api } from '#lib/api.js';
	import { data, run } from '#lib/store.svelte.js';
	import { bytes } from '#lib/format.js';
	import { canUnpack } from '#lib/toolfiles.svelte.js';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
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

	let { tool, title, description = '', top, empty, children } = $props();
	const { who } = tool, inside = who.replace('The', 'the');

	// again after each event of the images: somebody else may have added one
	$effect(() => {
		if (data.entries) tool.load().catch(() => {});
	});

	let input = $state(), deleting = $state(false), file = $state(null);
	const remove = () => run(async () => (await api.del(`${tool.path}/${encodeURIComponent(file.name)}`), await tool.load()), `${file.name} deleted`);
	let unpacking = $state(false), archive = $state({ files: [], left: [] }); // what comes out of the file
	const path = (f) => `${tool.path}/${encodeURIComponent(f.name)}/unpack`;
	const askUnpack = (f) => run(async () => ((archive = await api.get(path(f))), (file = f), (unpacking = true)));
	const unpack = () => run(async () => (await api.post(path(file)), await tool.load()), `${file.name} unpacked`);
	const plain = $derived(tool.files?.filter((f) => !f.folder) ?? []);
	let deletingAll = $state(false), all = $state({}); // as it was when the question came
	const askAll = () => ((all = { files: plain.length, size: plain.reduce((n, f) => n + f.size, 0) }), (deletingAll = true));
	const removeAll = () => run(async () => (await api.del(tool.path), await tool.load()), 'All files deleted');
	const unpacks = (f) => !f.folder && !f.problem && canUnpack(f.name);
	const isArchive = (f) => !f.folder && !f.problem && /\.(7z|rar|cab|gz|xz|txz|bz2|tbz2?|zst|tzst)$/i.test(f.name);
	const packed = (f) => (unpacks(f) ? `${who} cannot open archives` : isArchive(f) && 'Unpack it yourself, only ZIP and TAR work here');
	const isNsh = (f) => tool.path === '/uefi-shell' && /^startup\.nsh$/i.test(f.name);
	const nsh = 'Runs by itself on every machine that opens the shell';
</script>

{#if data.loaded && tool.files}
	<Card.Root>
		<Card.Header>
			<Card.Title class="flex min-w-0 items-center gap-2 text-xl">{@render title()}</Card.Title>
			{#if description}<Card.Description>{description}</Card.Description>{/if}
			<Card.Action><Button class="max-sm:h-11" onclick={() => input.click()}><PlusIcon /> Add files</Button></Card.Action>
		</Card.Header>
		<Card.Content>
			{@render top?.()}
			<input type="file" multiple hidden bind:this={input} onchange={(ev) => (tool.add([...ev.target.files]), (ev.target.value = ''))} />
			{#if tool.uploads.length || tool.files.length}
				<Item.Group class="gap-0">
					{#each tool.uploads as u, n (u.name)}<UploadRow {u} waiting={n > 0} Icon={FileIcon} oncancel={tool.cancel} />{/each}
					{#each tool.files.filter((f) => !tool.uploads.some((u) => u.name === f.name)) as f (f.name)}
						<Item.Root role="listitem" class="flex-nowrap rounded-none px-0 not-last:border-b-border">
							{#if f.problem}<TriangleAlertIcon class="text-warning size-5 shrink-0" />{:else}<FileIcon class="text-muted-foreground size-5 shrink-0" />{/if}
							<Item.Content class="min-w-0">
								<Item.Title class="w-full"><span class="min-w-0 font-mono break-all">{f.name}</span></Item.Title>
								<Item.Description class="line-clamp-none text-xs">
									{[!f.folder && bytes(f.size), f.dos && `${f.dos} in DOS`, f.problem || packed(f), isNsh(f) && nsh].filter(Boolean).join(' · ')}
								</Item.Description>
							</Item.Content>
							{#if unpacks(f)}<Button variant="outline" size="sm" class="max-sm:h-11" onclick={() => askUnpack(f)}>Unpack</Button>{/if}
							{#if !f.folder}
								<Button variant="ghost" size="icon" class="max-sm:size-11" title="Delete" aria-label="Delete {f.name}" onclick={() => ((file = f), (deleting = true))}><TrashIcon /></Button>
							{/if}
						</Item.Root>
					{/each}
				</Item.Group>
				{#if plain.length > 1}<Button variant="outline" size="sm" class="mt-3 max-sm:h-11" onclick={askAll}><TrashIcon /> Delete all files</Button>{/if}
				<p class="text-muted-foreground mt-3 text-sm">{@render children()}</p>
			{:else}
				<p class="text-muted-foreground rounded-lg border border-dashed px-4 py-10 text-center text-sm">{empty}</p>
			{/if}
		</Card.Content>
	</Card.Root>

	<FileDrop text="Drop the files here" onfiles={tool.add} />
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
			{#if archive.left.length}<li class="mt-2 text-xs break-words">Left out, {inside} cannot take them: {archive.left.join(', ')}</li>{/if}
		</ul>
	</ConfirmDialog>
{/if}
