<script>
	// One image: its facts, Update now, the kernel arguments and Delete, or Add while it is not in the menu.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { api } from '#lib/api.js';
	import { addImage, asked, data, run, updateNow } from '#lib/store.svelte.js';
	import { ago, bytes, dateTime, languageItems } from '#lib/format.js';
	import { isBusy, percent, progressText } from '#lib/image.js';
	import BackLink from '#lib/BackLink.svelte';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import OwnBadge from '#lib/OwnBadge.svelte';
	import SearchSelect from '#lib/SearchSelect.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Progress } from '#lib/components/ui/progress/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import ArrowLeftIcon from '@lucide/svelte/icons/arrow-left';
	import DownloadIcon from '@lucide/svelte/icons/download';
	import DiscIcon from '@lucide/svelte/icons/disc-3';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import RefreshIcon from '@lucide/svelte/icons/refresh-cw';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	const entry = $derived(data.entries.find((x) => x.id === page.params.id));
	// while Delete runs it is off already: the page stays until the list shows
	let removing = $state(false);
	const e = $derived(entry && !entry.always && (entry.enabled || removing) ? entry : null);
	const off = $derived(entry && !entry.always && !e ? entry : null);

	// "2 min ago" moves on
	let now = $state(Date.now());
	$effect(() => {
		const tick = setInterval(() => (now = Date.now()), 60_000);
		return () => clearInterval(tick);
	});
	const when = (t) => (t ? `${dateTime(t)} · ${ago(t, now)}` : 'Never');

	// [status, what that means, color]
	const status = $derived.by(() => {
		if (!e) return [];
		if (isBusy(e)) return [progressText(e)];
		if (e.problem) return ['Not in the menu', e.problem, 'text-destructive'];
		if (e.status === 'failed') return [e.version ? 'Update failed, the old version stays' : 'Download failed', e.error, 'text-destructive'];
		if (e.status === 'pending') return ['Not downloaded', '', 'text-warning'];
		return ['In the menu'];
	});

	// the id alone: a reload of the state must not take away what is being typed
	const id = $derived(e?.id);
	let args = $state('');
	let saving = $state(false);
	$effect(() => {
		if (id) args = untrack(() => e.args ?? '');
	});
	async function save(ev) {
		ev.preventDefault();
		saving = true;
		if (await run(() => api.put(`/entries/${id}`, { args }), 'Saved')) args = e?.args ?? '';
		saving = false;
	}

	// an ISO of somebody's own: what PXEChamp says of it, and its name
	const iso = $derived(e?.iso && data.isos.find((i) => i.file === e.iso));
	const isoPath = $derived(`/isos/${encodeURIComponent(e?.iso)}`);
	const same = $derived(iso && data.entries.find((o) => o.id === iso.same));
	let name = $state('');
	let naming = $state(false);
	$effect(() => {
		if (id) name = untrack(() => e.name);
	});
	async function rename(ev) {
		ev.preventDefault();
		naming = true;
		if (await run(() => api.put(isoPath, { name }), 'Saved')) name = e?.name ?? '';
		naming = false;
	}

	// a Windows: the picked one shows until the reload brings it
	let language = $state(''), changing = $state(false);
	const languages = $derived(languageItems(e?.languages ?? []));
	async function changeLanguage() {
		await run(() => api.put(`/entries/${id}`, { language }));
		language = '';
	}

	// another image in the menu that boots the same files: they stay, and so does their download
	// (Home Assistant OS has one of its own among those of Quick install, which goes)
	const sharing = $derived(e?.downloads && e.id !== 'home-assistant' && data.entries.find((o) => o.id !== e.id && o.enabled && o.status !== 'pick' && o.files === e.files));
	const removal = $derived.by(() => {
		if (sharing) return `Takes it out of the boot menu. Its files stay, ${sharing.name} uses them too.`;
		if (e?.iso) return `Deletes the ISO (${bytes(e.size)}).`;
		const busy = e && isBusy(e), folder = e?.own ? ' Its folder stays.' : '';
		if (e?.version) return `Takes it out of the boot menu${busy ? ', stops the download' : ''} and deletes its files (${bytes(e.size)}).${folder}`;
		return `Takes it out of the boot menu${busy ? ' and stops the download' : ''}.${folder}`;
	});
	let question = $state(''); // as it was at the click: the files go while the dialog is open
	function askRemove() {
		question = e.iso ? removal : `${removal} You can add it again${e.args ? ', its kernel arguments are kept' : ''}.`;
		removing = true;
	}
	async function remove() {
		if (!sharing) asked.delete(e.files);
		// replaceState: back must not lead to the page of an image that is gone
		if (await run(() => (e.iso ? api.del(isoPath) : api.put(`/entries/${id}`, { enabled: false })), `${e.name} deleted`)) await goto('/images', { replaceState: true });
	}
</script>

<svelte:head><title>{e || off ? `${entry.name} · ` : ''}PXEChamp</title></svelte:head>

{#snippet heading(e)}
	<Card.Title class="flex min-w-0 items-center gap-2 text-xl">
		<EntryIcon {e} class="text-muted-foreground size-6 shrink-0" /> <span class="min-w-0 break-words">{e.name} <OwnBadge {e} /></span>
	</Card.Title>
	<Card.Description>
		{#if e.category}<span class="capitalize">{e.category}</span>{/if}{e.category && e.tags?.length ? ' · ' : ''}{(e.tags ?? []).join(' · ')}
	</Card.Description>
{/snippet}

<!-- label left, value right (stacked on narrow screens), as on the page of a client -->
{#snippet row(label, value, note, color = '')}
	<div class="relative grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
		<dt class="text-muted-foreground">{label}</dt>
		<dd class="min-w-0 break-words">
			<span class={color}>{value}</span>
			{#if note}<span class="text-muted-foreground block whitespace-pre-wrap">{note}</span>{/if}
		</dd>
		<!-- on the divider, as in the list: nothing moves when an update starts -->
		{#if label === 'Status' && percent(e) != null}
			<Progress value={percent(e)} class="absolute inset-x-0 -bottom-px h-0.5 rounded-none" aria-label="{e.name}: update" />
		{/if}
	</div>
{/snippet}

{#if e}
	<BackLink href="/images">Images</BackLink>

	<Card.Root>
		<Card.Header>
			{@render heading(e)}
			{#if e.downloads}
				<Card.Action><Button loading={isBusy(e)} onclick={() => updateNow(e)}><RefreshIcon /> Update now</Button></Card.Action>
			{/if}
		</Card.Header>
		<Card.Content>
			<dl class="divide-y text-sm">
				{@render row('Status', status[0], status[1], status[2])}
				{#if e.own === 'plugin'}{@render row('Plugin', `custom/image-plugins/${e.id}`)}{/if}
				{#if iso}
					{@render row('ISO', `custom/isos/${e.iso}`, bytes(e.size))}
					{@render row('Checked', iso.text, iso.warnings?.join(' '))}
					{#if iso.editions}{@render row('Editions', iso.editions.join(', '))}{/if}
					{#if same}{@render row('Same system', same.name, same.enabled ? 'Is in the menu, too, and keeps itself current.' : 'In Add image, and keeps itself current. An ISO stays as it is.')}{/if}
				{/if}
				{#if e.downloads}
					{@render row('Version', e.version || '–')}
					{@render row('Size', e.version ? bytes(e.size) : '–')}
					{@render row('Last update', when(e.installed_at))}
					{@render row('Last check', when(e.checked_at))}
				{/if}
				{#if data.settings?.secure_boot && (e.version || !e.downloads)}
					{@render row('Secure Boot', e.secure_boot ? 'Can stay on' : 'Has to be off')}
				{/if}
				{@render row('Screen in the web UI', (e.screen ?? 'no') === 'no' ? "Can't be shown" : 'Can be shown')}
				{#if id === 'freedos'}
					<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
						<dt class="text-muted-foreground">Your files</dt>
						<dd><a href="/images/freedos-files" class="underline underline-offset-4">Files for FreeDOS</a></dd>
					</div>
				{/if}
			</dl>
		</Card.Content>
	</Card.Root>

	{#if iso}
		<Card.Root>
			<Card.Header><Card.Title>Name</Card.Title></Card.Header>
			<Card.Content>
				<form class="flex gap-2" onsubmit={rename}>
					<Input bind:value={name} maxlength={60} autocomplete="off" aria-label="Name" />
					<Button type="submit" variant="outline" loading={naming} disabled={name.trim() === e.name}>Save</Button>
				</form>
			</Card.Content>
		</Card.Root>
	{/if}

	{#if e.languages}
		<Card.Root>
			<Card.Header>
				<Card.Title>Language</Card.Title>
				<Card.Description>Another language downloads this Windows again.</Card.Description>
			</Card.Header>
			<Card.Content>
				<SearchSelect items={languages} value={language || e.language} onpick={(l) => l !== e.language && ((language = l), (changing = true))} aria-label="Language" />
			</Card.Content>
		</Card.Root>
		<ConfirmDialog
			bind:open={() => changing, (open) => ((changing = open), open || (language = ''))}
			title="Change to {languages.find((l) => l.value === language)?.label}?"
			confirm="Download"
			keep="Cancel"
			variant="default"
			Icon={DownloadIcon}
			onconfirm={changeLanguage}>Downloads about {bytes(e.download_size)}. Until then the one that is there stays, then it is deleted.</ConfirmDialog
		>
	{/if}

	{#if e.kernel}
		<Card.Root>
			<Card.Header>
				<Card.Title>Kernel arguments</Card.Title>
			</Card.Header>
			<Card.Content>
				<form class="flex gap-2" onsubmit={save}>
					<Input bind:value={args} placeholder="e.g. nomodeset console=ttyS0" autocomplete="off" autocapitalize="off" spellcheck="false" class="font-mono" aria-label="Kernel arguments" />
					<Button type="submit" variant="outline" loading={saving} disabled={args.trim() === (e.args ?? '')}>Save</Button>
				</form>
			</Card.Content>
		</Card.Root>
	{/if}

	<Card.Root>
		<Card.Header>
			<Card.Title>Delete image</Card.Title>
			<Card.Description>{removal}</Card.Description>
			<Card.Action><Button variant="destructive" onclick={askRemove}><TrashIcon /> Delete</Button></Card.Action>
		</Card.Header>
	</Card.Root>

	<ConfirmDialog bind:open={removing} title="Delete {e.name}?" onconfirm={remove}>{question}</ConfirmDialog>
{:else if off}
	<BackLink href="/images">Images</BackLink>

	<Card.Root>
		<Card.Header>{@render heading(off)}</Card.Header>
		<Card.Content class="flex flex-wrap items-center gap-x-3 gap-y-2 text-sm">
			<Button variant="outline" class="max-sm:h-11" onclick={() => addImage(off)}><PlusIcon /> Add {off.name}</Button>
			<span class="text-muted-foreground">{[off.download_size && `${bytes(off.download_size)} download`, off.note].filter(Boolean).join(' · ')}</span>
		</Card.Content>
	</Card.Root>
{:else if data.loaded}
	<Empty.Root>
		<Empty.Header>
			<Empty.Media variant="icon"><DiscIcon /></Empty.Media>
			<Empty.Title>No page for this image</Empty.Title>
			<Empty.Description>
				{entry?.always ? 'It is always in the boot menu.' : 'It is not in the boot menu.'}
			</Empty.Description>
		</Empty.Header>
		<Empty.Content><Button variant="outline" href="/images"><ArrowLeftIcon /> Images</Button></Empty.Content>
	</Empty.Root>
{/if}
