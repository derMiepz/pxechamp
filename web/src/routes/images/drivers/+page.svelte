<script>
	// Drivers for Windows, from drivers in the data directory.
	import { api } from '#lib/api.js';
	import { data, run } from '#lib/store.svelte.js';
	import { bytes } from '#lib/format.js';
	import { addDropped, addFiles, addFolder, cancelUpload, drivers, loadDrivers, uploads } from '#lib/drivers.svelte.js';
	import BackLink from '#lib/BackLink.svelte';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import FileDrop from '#lib/FileDrop.svelte';
	import Fold from '#lib/Fold.svelte';
	import UploadRow from '#lib/UploadRow.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import FolderIcon from '@lucide/svelte/icons/folder';
	import PackageIcon from '@lucide/svelte/icons/package';
	import PackageOpenIcon from '@lucide/svelte/icons/package-open';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import TrashIcon from '@lucide/svelte/icons/trash-2';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	// again after each event of the images: somebody else may have added one
	$effect(() => {
		if (data.entries) loadDrivers().catch(() => {});
	});

	let input = $state(), folderInput = $state(), opened = $state({});
	const own = $derived(drivers.packs?.filter((p) => p.own) ?? []);
	const yours = $derived(drivers.packs?.filter((p) => !p.own) ?? []);
	const loads = $derived((drivers.packs ?? []).reduce((n, p) => n + p.loads, 0));

	let pack = $state(null), deleting = $state(false), unpacking = $state(false);
	const path = (p) => `/drivers/${encodeURIComponent(p.name)}`;
	const remove = () => run(async () => (await api.del(path(pack)), await loadDrivers()), `${pack.name} deleted`);
	const unpack = () => run(async () => (await api.post(path(pack) + '/unpack'), await loadDrivers()), `${pack.name} unpacked`);
	const askUnpack = (p) => ((pack = p), (unpacking = true));
	// the next one that has just come
	$effect(() => {
		if (unpacking || deleting || !drivers.ask.length) return;
		const name = drivers.ask.shift(), p = drivers.packs?.find((p) => p.archive && p.name === name);
		if (p) askUnpack(p);
	});

	const count = (n) => `${n} ${n === 1 ? 'driver' : 'drivers'}`;
	const classes = { net: 'Network card', 'wi-fi': 'Wi-Fi', scsiadapter: 'Disk controller', hdc: 'Disk controller', display: 'Graphics', media: 'Sound', system: 'Chipset', usb: 'USB', bluetooth: 'Bluetooth' };
	const what = (d) => [classes[d.class.toLowerCase()] ?? d.class, d.provider, d.version, d.date, d.windows && `${d.windows} and newer`].filter(Boolean).join(' · ');
	const more = (d) => (d.devices > 1 ? ` and ${d.devices - 1} more` : '');
</script>

<svelte:head><title>Windows drivers · PXEChamp</title></svelte:head>

{#snippet facts(d)}
	{#if d.problem}<span class="text-warning">{d.problem}</span>{' · '}{/if}{what(d)}
{/snippet}

{#snippet row(p)}
	{@const one = p.drivers.length === 1 ? p.drivers[0] : null}
	{@const bad = p.problem || (p.drivers.length && p.drivers.every((d) => d.problem))}
	{@const Icon = bad ? TriangleAlertIcon : p.archive ? PackageIcon : FolderIcon}
	<Item.Root role="listitem" class="flex-nowrap items-start rounded-none px-0 not-last:border-b-border">
		<Icon class="{bad ? 'text-warning' : 'text-muted-foreground'} mt-0.5 size-5 shrink-0" />
		<Item.Content class="min-w-0">
			{#if p.drivers.length > 1}
				<Fold title={p.name || 'Without a folder'} description="{count(p.drivers.length)} · {bytes(p.size)}" open={opened[p.name] ?? false} onchange={(open) => (opened[p.name] = open)} titleClass="text-sm break-all">
					<ul class="mt-2 grid gap-2">
						{#each p.drivers as d (d.file)}
							<li class="grid gap-0.5 text-xs">
								<span class="font-medium break-words">{d.name}{more(d)}</span>
								<span class="text-muted-foreground break-words">{@render facts(d)}</span>
								{#if d.name !== d.file}<span class="text-muted-foreground font-mono break-all">{d.file}</span>{/if}
							</li>
						{/each}
					</ul>
				</Fold>
			{:else}
				<Item.Title class="w-full"><span class="min-w-0 break-words">{one ? one.name + more(one) : p.name}</span></Item.Title>
				<Item.Description class="line-clamp-none text-xs">
					{#if p.problem}<span class="text-warning">{p.problem}</span>{:else if p.archive}{count(p.found)}, not unpacked{:else if one}{@render facts(one)}{:else}No .inf file{/if}{' · '}{bytes(p.size)}
				</Item.Description>
				{#if one && p.name}<span class="text-muted-foreground font-mono text-xs break-all">{p.name}</span>{/if}
			{/if}
		</Item.Content>
		{#if p.archive && !p.problem}<Button variant="outline" size="sm" class="max-sm:h-11" onclick={() => askUnpack(p)}>Unpack</Button>{/if}
		{#if !p.own && p.name}
			<Button variant="ghost" size="icon" class="max-sm:size-11" title="Delete" aria-label="Delete {p.name}" onclick={() => ((pack = p), (deleting = true))}><TrashIcon /></Button>
		{/if}
	</Item.Root>
{/snippet}

{#if data.loaded && drivers.packs}
	<BackLink href="/images">Images</BackLink>

	<Card.Root>
		<Card.Header>
			<Card.Title class="flex min-w-0 items-center gap-2 text-xl"><EntryIcon e={{ id: 'windows-drivers' }} class="text-muted-foreground size-6 shrink-0" /> Windows drivers</Card.Title>
			<Card.Description>For all Windows images and ISOs. Before Windows 11 24H2 and Server 2025 only drivers of network cards work, and only during the setup.</Card.Description>
			<Card.Action class="flex gap-2">
				<Button variant="outline" class="max-sm:hidden" onclick={() => folderInput.click()}><FolderIcon /> Add folder</Button>
				<Button class="max-sm:h-11" onclick={() => input.click()}><PlusIcon /> Add files</Button>
			</Card.Action>
		</Card.Header>
		<Card.Content>
			<input type="file" multiple hidden bind:this={input} onchange={(ev) => (addFiles([...ev.target.files]), (ev.target.value = ''))} />
			<input type="file" webkitdirectory hidden bind:this={folderInput} onchange={(ev) => (addFolder([...ev.target.files]), (ev.target.value = ''))} />
			{#if uploads.length || yours.length}
				<Item.Group class="gap-0">
					{#each uploads as u, n (u.name)}<UploadRow {u} waiting={n > 0} Icon={PackageIcon} oncancel={cancelUpload} />{/each}
					{#each yours.filter((p) => !uploads.some((u) => u.name === p.name)) as p (p.name)}{@render row(p)}{/each}
				</Item.Group>
			{:else}
				<p class="text-muted-foreground rounded-lg border border-dashed px-4 py-10 text-center text-sm">Drop a .cab or .zip here, or a folder with the .inf, .sys and .cat files of a driver.</p>
			{/if}
			{#if loads > 100e6}<p class="text-warning mt-3 text-sm">Every machine loads {bytes(loads)} of drivers before the setup. Delete those you do not need.</p>{/if}
			{#if own.length}
				<h2 class="text-muted-foreground mt-6 text-xs font-medium">From PXEChamp</h2>
				<Item.Group class="gap-0">{#each own as p (p.name)}{@render row(p)}{/each}</Item.Group>
			{/if}
		</Card.Content>
	</Card.Root>

	<FileDrop text="Drop the driver here" onfiles={addDropped} />
	<ConfirmDialog bind:open={deleting} title="Delete {pack?.name}?" onconfirm={remove}>Deletes it from the server.</ConfirmDialog>
	<ConfirmDialog bind:open={unpacking} title="Unpack {pack?.name}?" confirm="Unpack" keep="Not now" variant="default" Icon={PackageOpenIcon} onconfirm={unpack}>It has {count(pack?.found ?? 0)}. Windows cannot read archives.</ConfirmDialog>
{/if}
