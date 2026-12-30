<script>
	// Everything that is not in the menu, with a search. It stays open: several can be added.
	// Also for the systems of Quick install, with texts of their own.
	import { bytes, matches } from '#lib/format.js';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import OwnBadge from '#lib/OwnBadge.svelte';
	import WindowsChoice from '#lib/WindowsChoice.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import ArrowLeftIcon from '@lucide/svelte/icons/arrow-left';
	import CheckIcon from '@lucide/svelte/icons/check';
	import DownloadIcon from '@lucide/svelte/icons/download';
	import ExternalLinkIcon from '@lucide/svelte/icons/external-link';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';
	import LinkIcon from '@lucide/svelte/icons/link';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import UploadIcon from '@lucide/svelte/icons/upload';
	import { tick, untrack } from 'svelte';

	let {
		entries,
		open = $bindable(false),
		onadd,
		title = 'Add image',
		placeholder = 'Name, category or tag',
		empty = 'All images are in the menu.',
		headings = true, // of the categories
		faults = [], // the images of your own that can not be used: id, problem
		onfiles, // gets the ISOs that somebody picks; without it there are no buttons for ISOs
		onlink // gets the link of an ISO, throws what is wrong with it
	} = $props();
	let link = $state('');
	let linkError = $state('');
	let asking = $state(false);
	let linking = $state(false); // the field has the place of the buttons
	let linkInput = $state(null), linkButton = $state(null);
	async function openLink() {
		linking = true;
		await tick();
		linkInput.focus();
	}
	// a Windows has questions first: they take the place of the list, which stays below as it is
	let choosing = $state(null);
	let addButton;
	function add(e, ev) {
		if (!e.terms && !e.languages) return onadd(e);
		addButton = ev.currentTarget;
		choosing = e;
	}
	async function back() {
		choosing = null;
		await tick();
		addButton.focus({ preventScroll: true });
	}
	function addChosen(answers) {
		onadd(entries.find((e) => e.id === choosing.id) ?? choosing, answers); // the list may be a new one
		back();
	}
	async function onEscapeKeydown(ev) {
		if (choosing) {
			ev.preventDefault();
			return back();
		}
		if (!linking) return;
		ev.preventDefault(); // the field first, then the dialog
		if (asking) return;
		link = linkError = '';
		linking = false;
		await tick();
		linkButton.focus();
	}
	async function sendLink(ev) {
		ev.preventDefault();
		asking = true;
		linkError = '';
		try {
			await onlink(link);
			link = '';
			open = false;
		} catch (e) {
			linkError = e.message;
		}
		asking = false;
	}
	// VMware gives it only to people with an account: we say where
	const esxi = { id: 'esxi', name: 'VMware ESXi', category: 'install', tags: ['server'] };
	let howTo = $state(false);
	let fileInput = $state();
	function pick() {
		onfiles([...fileInput.files]);
		fileInput.value = '';
		open = false;
	}
	let search = $state('');
	let content = $state(null);
	function onOpenAutoFocus(ev) {
		if (!matchMedia('(pointer: coarse)').matches) return;
		ev.preventDefault(); // the keyboard would cover the list
		content.focus();
	}
	let listed = $state([]); // the ids that were off when it opened: an added one stays in its place
	$effect(() => {
		if (!open) return;
		search = link = linkError = '';
		howTo = linking = false;
		choosing = null;
		listed = untrack(() => entries.filter((e) => !e.enabled).map((e) => e.id));
	});
	const found = $derived(entries.filter((e) => (!e.enabled || listed.includes(e.id)) && matches(search, e.name, e.category, [...(e.tags ?? []), e.own])));
	const groups = $derived.by(() => {
		const all = Object.groupBy(found, (e) => e.category);
		if (onlink && matches(search, esxi.name, esxi.category, esxi.tags)) all.install = [...(all.install ?? []), esxi].sort((a, b) => a.name.localeCompare(b.name));
		return Object.entries(all);
	});
</script>

<Dialog.Root bind:open>
	<Dialog.Content bind:ref={content} class="sm:max-w-lg" {onOpenAutoFocus} {onEscapeKeydown}>
		<Dialog.Header class="flex-row items-center gap-1">
			{#if choosing}<Button variant="ghost" size="icon-sm" class="-my-2 -ml-2" aria-label="Back" title="Back" onclick={back}><ArrowLeftIcon /></Button>{/if}
			<Dialog.Title>{choosing?.name ?? title}</Dialog.Title>
		</Dialog.Header>
		<div class="grid min-w-0">
			<div class={['col-start-1 row-start-1 grid min-w-0 gap-4', choosing && 'opacity-0']} inert={!!choosing}>
				<!-- the first field: it has the focus when the dialog opens -->
				<Input type="search" bind:value={search} class="[&::-webkit-search-cancel-button]:hidden" {placeholder} aria-label="Search" autocomplete="off" spellcheck="false" />
				{#if onfiles && !linking}
					<input type="file" accept=".iso" multiple hidden bind:this={fileInput} onchange={pick} />
					<div class="grid grid-cols-2 gap-2">
						<Button variant="outline" class="max-sm:h-11" onclick={() => fileInput.click()}><UploadIcon /> Upload ISO</Button>
						<Button variant="outline" class="max-sm:h-11" bind:ref={linkButton} onclick={openLink}><LinkIcon /> ISO from a link</Button>
					</div>
				{:else if onfiles}
					<form class="grid gap-1.5" onsubmit={sendLink}>
						<div class="flex gap-2">
							<Input bind:ref={linkInput} bind:value={link} inputmode="url" class="max-sm:h-11" placeholder="Link to an ISO" aria-label="Link to an ISO" aria-invalid={!!linkError} autocomplete="off" autocapitalize="off" spellcheck="false" />
							<Button type="submit" variant="outline" class="max-sm:h-11" disabled={asking || !link.trim()}>{#if asking}<Spinner />{:else}<DownloadIcon />{/if} Download</Button>
						</div>
						{#if linkError}<p class="text-destructive text-xs break-words" role="alert">{linkError}</p>{/if}
					</form>
				{/if}
				<!-- one height, so that the dialog does not move while you type; the rows are as wide as the
				     search field, the scroll bar is in the padding next to them -->
				<div class="@container -mx-4 -mb-4 overflow-hidden rounded-b-xl border-t">
					<div class="h-[min(28rem,60dvh)] [scrollbar-width:thin] overflow-x-hidden overflow-y-auto">
						<div class="ml-4 w-[calc(100cqw-2rem)] pb-4">
							{#each search.trim() ? [] : faults as f (f.id)}
								<Item.Root class="flex-nowrap rounded-none border-x-0 border-t-0 border-b-border px-0">
									<TriangleAlertIcon class="text-warning size-5 shrink-0" />
									<Item.Content class="min-w-0">
										<Item.Title class="break-all">{f.id}</Item.Title>
										<Item.Description class="line-clamp-none text-xs break-words whitespace-pre-line">{f.problem}</Item.Description>
									</Item.Content>
								</Item.Root>
							{/each}
							{#each groups as [category, entries] (category)}
								{#if headings}<h3 class="text-muted-foreground mt-4 text-xs font-medium capitalize">{category}</h3>{/if}
								<Item.Group class="gap-0">
									{#each entries as e (e.id)}
										<Item.Root role="listitem" class="flex-nowrap rounded-none border-x-0 px-0 not-last:border-b-border">
											<EntryIcon {e} class="text-muted-foreground size-5 shrink-0" />
											<Item.Content class="min-w-0">
												<div class="flex flex-wrap items-center gap-x-2 gap-y-1">
													<Item.Title>{e.name}</Item.Title>
													<OwnBadge {e} />
													{#if e.tags}<span class="text-muted-foreground text-xs">{e.tags.join(' · ')}</span>{/if}
												</div>
												{#if e.download_size || e.note}
													<Item.Description class="line-clamp-none text-xs">
														{[e.download_size && `${bytes(e.download_size)} download`, e.note].filter(Boolean).join(' · ')}
													</Item.Description>
												{/if}
											</Item.Content>
											{#if e === esxi}
												<Button variant="outline" size="sm" class="w-20" aria-expanded={howTo} aria-label="How to get {e.name}" onclick={() => (howTo = !howTo)}>How to</Button>
											{:else}
											<!-- aria-disabled, not disabled: that would take the focus away -->
											<Button
												variant={e.enabled ? 'ghost' : 'outline'}
												size="sm"
												class="w-20 {e.enabled ? 'text-success hover:text-success pointer-events-none' : ''}"
												aria-disabled={e.enabled}
												aria-label="{e.enabled ? 'Added' : 'Add'}: {e.name}"
												onclick={(ev) => !e.enabled && add(e, ev)}
											>
												{#if e.enabled}<CheckIcon /> Added{:else}<PlusIcon /> Add{/if}
											</Button>
											{/if}
										</Item.Root>
										{#if e === esxi && howTo}
											<div class="grid justify-items-start gap-3 py-3 text-sm">
												<p>Broadcom wants a free account. There: My Downloads, "Free Software Downloads available HERE", VMware vSphere Hypervisor, 8.0U3e. Then upload the ISO or paste its link.</p>
												<div class="flex flex-wrap gap-2">
													<Button variant="outline" size="sm" class="max-sm:h-11" href="https://support.broadcom.com" target="_blank" rel="noreferrer"><ExternalLinkIcon /> support.broadcom.com</Button>
													<Button variant="outline" size="sm" class="max-sm:h-11" onclick={openLink}><LinkIcon /> ISO from a link</Button>
												</div>
											</div>
										{/if}
									{/each}
								</Item.Group>
							{:else}
								<p class="text-muted-foreground py-8 text-center text-sm">{search.trim() ? 'Nothing found.' : empty}</p>
							{/each}
						</div>
					</div>
				</div>
			</div>
			{#if choosing}<WindowsChoice e={choosing} back="Back" focus class="col-start-1 row-start-1" onback={back} onadd={addChosen} />{/if}
		</div>
	</Dialog.Content>
</Dialog.Root>
