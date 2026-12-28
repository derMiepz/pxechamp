<script>
	// Quick install: the machines on which it waits or runs, the systems that it offers, and the
	// defaults. Kept current by the events of the store.
	import { api } from '#lib/api.js';
	import { data, reloadClients, run, updateNow } from '#lib/store.svelte.js';
	import { ago, bytes, clientName, dateTime, installStates } from '#lib/format.js';
	import { isBusy, percent, progressText } from '#lib/image.js';
	import AnswerFiles from '#lib/AnswerFiles.svelte';
	import AddImage from '#lib/AddImage.svelte';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import InstallDefaults from '#lib/InstallDefaults.svelte';
	import PostInstallScripts from '#lib/PostInstallScripts.svelte';
	import SSHKeys from '#lib/SSHKeys.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Progress } from '#lib/components/ui/progress/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import RefreshIcon from '@lucide/svelte/icons/refresh-cw';
	import TrashIcon from '@lucide/svelte/icons/trash-2';
	import ZapIcon from '@lucide/svelte/icons/zap';

	const e = $derived(data.entries.find((x) => x.id === 'quick-install'));
	const busy = $derived(e && isBusy(e));
	const machines = $derived(data.clients.filter((c) => installStates[c.install?.state]));

	// "2 min ago" moves on, and a machine that was turned off sends no event
	let now = $state(Date.now());
	$effect(() => {
		const tick = setInterval(() => {
			now = Date.now();
			reloadClients();
		}, 60_000);
		return () => clearInterval(tick);
	});

	// Quick install offers each Windows of ours that is on (quickmenu.go)
	const windows = $derived(data.entries.filter((x) => e?.variants?.some((v) => v.id === `quick-install/${x.id}`)));
	const added = $derived(e?.systems.filter((s) => s.picked) ?? []);
	// for the dialog a system is like an image
	const systems = $derived(e?.systems.map((s) => ({ ...s, category: 'install', enabled: s.picked, download_size: s.size })) ?? []);
	let adding = $state(false);
	function add({ id, name }) {
		// at once, the reload brings the rest. The server adds it to those that it has: two quick clicks lose none
		e.systems.find((s) => s.id === id).picked = true;
		if (!busy) Object.assign(e, { status: 'queued', progress: null });
		run(() => api.put(`/entries/${e.id}`, { add: id }), `${name} added`);
	}

	let removing = $state(null); // stays while the question fades out
	let asking = $state(false);
	let question = $state(''); // as it was at the click
	function askRemove(s) {
		removing = s;
		question = `Quick install no longer offers it${loading(s) ? ', and its download stops' : ''}${s.installed_at ? `, and its file is deleted (${bytes(s.size)})` : ''}. You can add it again.`;
		if (added.length === 1 && !windows.length) question += ' It is the last one: Quick install goes out of the boot menu.';
		asking = true;
	}
	const remove = () => run(() => api.put(`/entries/${e.id}`, { remove: removing.id }), `${removing.name} removed`);

	// user, password, keyboard, SSH keys and post-install scripts
	let defaults = $state(null);
	const reload = async () => (defaults = await api.get('/install/defaults').catch(() => defaults));
	$effect(() => void reload());

	const loading = (s) => busy && e.progress?.file === s.file;
	// what takes the place of size and date
	function doing(s) {
		if (loading(s)) return progressText(e);
		if (s.picked && !s.installed_at) return busy ? 'Waiting for its download' : 'Not downloaded';
	}
	// the update as a whole: what belongs to no system
	const facts = $derived.by(() => {
		if (busy) return e.progress?.file ? 'Downloading' : progressText(e);
		return [e.installed_at && `Updated ${ago(e.installed_at, now)}`, e.checked_at && `checked ${ago(e.checked_at, now)}`].filter(Boolean).join(' · ');
	});
</script>

<svelte:head><title>Quick install · PXEChamp</title></svelte:head>

{#if data.loaded && e}
	{#if machines.length}
		<Card.Root>
			<Card.Header><Card.Title>Installing now</Card.Title></Card.Header>
			<Card.Content>
				<!-- -mx-2: the lines and the hover of a row are wider than its text, as in the tables -->
				<Item.Group class="-mx-2 w-auto gap-0">
					{#each machines as c (c.mac)}
						{@const { state, percent } = c.install}
						<div role="listitem" class="not-last:border-b">
							<Item.Root class="[a]:hover:bg-muted/50 rounded-none border-0 px-2 focus-visible:ring-inset">
								{#snippet child({ props })}
									<a href="/clients/{c.mac}#quick-install" {...props}>
										<Item.Content class="min-w-0">
											<Item.Title class="max-w-full"><span class="truncate">{clientName(c)}</span></Item.Title>
											<Item.Description>
												{[(c.name || c.hostname) && c.model, installStates[state] + (percent ? ` ${percent} %` : '')].filter(Boolean).join(' · ')}
											</Item.Description>
											{#if percent}<Progress value={percent} class="mt-1" aria-label="{clientName(c)}: installation" />{/if}
										</Item.Content>
										<ChevronRightIcon class="text-muted-foreground size-4" />
									</a>
								{/snippet}
							</Item.Root>
						</div>
					{/each}
				</Item.Group>
			</Card.Content>
		</Card.Root>
	{/if}

	<Card.Root>
		<Card.Header>
			<Card.Title>Linux</Card.Title>
			<Card.Description>What Quick install offers.</Card.Description>
			{#if added.length}
				<Card.Action class="flex gap-2">
					<Button variant="outline" loading={busy} onclick={() => updateNow(e)}><RefreshIcon /> <span class="max-sm:sr-only">Update now</span></Button>
					<Button onclick={() => (adding = true)}><PlusIcon /> Add system</Button>
				</Card.Action>
			{/if}
		</Card.Header>
		<Card.Content>
			{#if added.length}
				{#if e.status === 'failed'}
					<p class="text-destructive mb-2 text-sm break-words">{e.version ? 'Update failed, the old version stays' : 'Download failed'}: {e.error}</p>
				{/if}
				{#if data.settings?.secure_boot && e.version && !e.secure_boot}
					<p class="text-warning mb-2 text-sm">Secure Boot has to be off until you click Update now.</p>
				{/if}
				<!-- as ImageTable: below sm the rows stack and there is no header -->
				<div class="-mx-2">
					<Table.Root class="mb-px table-fixed max-sm:block">
						<Table.Header class="max-sm:hidden">
							<Table.Row class="hover:bg-transparent">
								<Table.Head>System</Table.Head>
								<Table.Head class="w-32 lg:w-52">Size</Table.Head>
								<Table.Head class="w-28 lg:w-32">Downloaded</Table.Head>
								<Table.Head class="w-12"><span class="sr-only">Remove</span></Table.Head>
							</Table.Row>
						</Table.Header>
						<Table.Body class="max-sm:block">
							{#each added as s (s.id)}
								{@const text = doing(s)}
								{@const date = s.installed_at && ago(s.installed_at, now)}
								<Table.Row class="relative max-sm:flex max-sm:min-h-15 max-sm:items-center max-sm:px-2">
									<Table.Cell class="py-2.5 max-sm:min-w-0 max-sm:flex-1 max-sm:p-0 max-sm:py-2.5">
										<div class="flex items-center gap-2.5">
											<EntryIcon e={{ id: s.id, category: 'install' }} class="text-muted-foreground size-5 shrink-0" />
											<div class="min-w-0">
												<p class="truncate font-medium">{s.name}</p>
												<p class="text-muted-foreground truncate text-xs tabular-nums sm:hidden">
													{text ?? [bytes(s.size), date && `downloaded ${date}`].filter(Boolean).join(' · ')}
												</p>
											</div>
										</div>
										{#if loading(s) && percent(e) != null}
											<Progress value={percent(e)} class="absolute inset-x-0 -bottom-px h-0.5 w-auto rounded-none" aria-label="{s.name}: download" />
										{/if}
									</Table.Cell>
									<!-- the text runs on over the empty cell next to it -->
									<Table.Cell class="text-muted-foreground py-2.5 tabular-nums max-sm:hidden">{text ?? bytes(s.size)}</Table.Cell>
									<Table.Cell class="text-muted-foreground py-2.5 tabular-nums max-sm:hidden">
										{#if !text}<span title={date && dateTime(s.installed_at)}>{date || '–'}</span>{/if}
									</Table.Cell>
									<Table.Cell class="py-2.5 text-right max-sm:p-0">
										<Button variant="ghost" size="icon-sm" aria-label="Remove {s.name}" title="Remove" onclick={() => askRemove(s)}><TrashIcon /></Button>
									</Table.Cell>
								</Table.Row>
							{/each}
						</Table.Body>
					</Table.Root>
				</div>
				<p class="text-muted-foreground mt-4 text-xs" title={busy ? undefined : `Last update ${dateTime(e.installed_at)}, last check ${dateTime(e.checked_at)}`}>{facts}</p>
			{:else}
				<Empty.Root>
					<Empty.Header>
						<Empty.Media variant="icon"><ZapIcon /></Empty.Media>
						<Empty.Title>No systems yet</Empty.Title>
						{#if !windows.length}<Empty.Description>Without a system, Quick install is not in the boot menu.</Empty.Description>{/if}
					</Empty.Header>
					<Empty.Content><Button onclick={() => (adding = true)}><PlusIcon /> Add system</Button></Empty.Content>
				</Empty.Root>
			{/if}
		</Card.Content>
	</Card.Root>

	<Card.Root>
		<Card.Header>
			<Card.Title>Windows</Card.Title>
			<Card.Description>Quick install offers each Windows that is on the page <a class="underline" href="/images">Images</a>.</Card.Description>
		</Card.Header>
		{#if windows.length}
			<Card.Content>
				<ul>
					{#each windows as w (w.id)}
						<li class="flex min-h-11 items-center gap-2.5 not-last:border-b"><EntryIcon e={w} class="text-muted-foreground size-5 shrink-0" /><span class="font-medium">{w.name}</span></li>
					{/each}
				</ul>
			</Card.Content>
		{/if}
	</Card.Root>

	<AddImage
		entries={systems}
		bind:open={adding}
		onadd={add}
		title="Add system"		placeholder="Name"
		empty="All systems are added."
		headings={false}
	/>
	<ConfirmDialog bind:open={asking} title="Remove {removing?.name}?" confirm="Remove" onconfirm={remove}>{question}</ConfirmDialog>

	{#if defaults}
		<InstallDefaults saved={defaults} {reload} />
		<SSHKeys keys={defaults.key_list} {reload} />
		<PostInstallScripts scripts={defaults.scripts} {reload} />
		<AnswerFiles files={defaults.answer_files} {reload} />
	{/if}
{/if}
