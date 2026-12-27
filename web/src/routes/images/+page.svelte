<script>
	// Images: what the boot menu offers, in its groups and order.
	// "Add image" has the rest. Last comes what is always in the menu.
	// Kept current by the events of the store.
	import { api } from '#lib/api.js';
	import { data, run } from '#lib/store.svelte.js';
	import { bytes } from '#lib/format.js';
	import { addISOs, addLink, cancelUpload, uploads } from '#lib/isos.svelte.js';
	import AddImage from '#lib/AddImage.svelte';
	import BuiltIn from '#lib/BuiltIn.svelte';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import FileDrop from '#lib/FileDrop.svelte';
	import ImageTable from '#lib/ImageTable.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import RefreshIcon from '@lucide/svelte/icons/refresh-cw';

	const images = $derived(data.entries.filter((e) => !e.always));
	const categories = ['install', 'rescue', 'security', 'tools'];
	const groups = $derived(
		Object.entries(Object.groupBy([...images.filter((e) => e.enabled), ...isos], (e) => e.category)).sort(([a], [b]) => categories.indexOf(a) - categories.indexOf(b))
	);

	// the ISOs that are no images: on their way (from this browser, or loaded by the server), or they can not start
	const isos = $derived([
		...uploads.filter((u) => !data.isos.some((i) => i.file === u.name)).map((u, n) => ({
			id: `upload ${u.name}`, name: u.name, own: 'iso', category: 'tools', status: 'updating',
			progress: n ? { phase: 'waiting' } : { phase: 'uploading', done: u.done, total: u.size }, action: { label: 'Cancel', run: () => cancelUpload(u.name) }
		})),
		...data.isos.filter((i) => i.state !== 'ok').map((i) => {
			const same = data.entries.find((e) => e.id === i.same);
			const e = { id: i.id, name: i.name, own: 'iso', same: i.same, category: same?.category ?? 'tools' };
			const stop = () => run(() => api.del(`/isos/${encodeURIComponent(i.file)}`));
			if (i.state === 'failed') return { ...e, reason: i.text, action: { label: 'Remove', run: stop } };
			const ask = { label: 'Remove', run: () => ((iso = i), (removing = true)) };
			if (i.state === 'problem') return { ...e, reason: `${i.text}${same && !same.enabled ? ` Take ${same.name} from Add image.` : ''} · ${bytes(i.size)}`, action: ask };
			const phase = { loading: 'downloading', copying: 'copying', checking: 'resolving' }[i.state];
			return { ...e, status: 'updating', progress: { phase, done: i.size, total: i.state === 'checking' ? 0 : i.total }, action: i.state === 'loading' ? { label: 'Cancel', run: stop } : ask };
		})
	]);
	let iso = $state(null), removing = $state(false);
	const remove = () => run(() => api.del(`/isos/${encodeURIComponent(iso.file)}`), `${iso.name} removed`);

	const more = $derived(images.filter((e) => !e.enabled).length);

	let adding = $state(false);
	function add(e) {
		// at once, the reload brings the rest
		Object.assign(e, { enabled: true, status: e.downloads ? 'queued' : 'ok' });
		run(() => api.put(`/entries/${e.id}`, { enabled: true }), `${e.name} added`);
	}

	const updateAll = () => run(() => api.post('/v1/images/update'));

	// "updated 2 min ago" moves on
	let now = $state(Date.now());
	$effect(() => {
		const tick = setInterval(() => (now = Date.now()), 60_000);
		return () => clearInterval(tick);
	});
</script>

<svelte:head><title>Images · PXEChamp</title></svelte:head>

{#if data.loaded}
	<Card.Root>
		<Card.Header>
			<Card.Title>Images</Card.Title>
			<Card.Description>{bytes(data.about.free)} free of {bytes(data.about.total)}{more ? ` · ${more} more ready to add` : ''}</Card.Description>
			<Card.Action class="flex gap-2">
				<Button variant="outline" onclick={updateAll} title="Update all" disabled={!data.entries.some((e) => e.enabled && e.downloads && e.status !== 'pick')}><RefreshIcon /> <span class="max-sm:sr-only">Update all</span></Button>
				<Button onclick={() => (adding = true)}><PlusIcon /> Add image</Button>
			</Card.Action>
		</Card.Header>
		<Card.Content>
			<ImageTable {groups} {now} />
			<p class="text-muted-foreground mt-4 text-xs">
				Your own images: <code class="font-mono break-all">{data.about.server.data}/custom/image-plugins/</code><br />
				ISOs, instead of an upload: <code class="font-mono break-all">{data.about.server.data}/custom/isos/</code>
			</p>
			<BuiltIn />
		</Card.Content>
	</Card.Root>

	<ConfirmDialog bind:open={removing} title="Remove {iso?.name}?" confirm="Remove" onconfirm={remove}>Deletes the ISO ({bytes(iso?.size ?? 0)}).</ConfirmDialog>
	<AddImage entries={images} faults={data.plugins} bind:open={adding} onadd={add} onfiles={addISOs} onlink={addLink} />
	<FileDrop text="Drop the ISO here" onfiles={(files) => ((adding = false), addISOs(files))} />
{/if}
