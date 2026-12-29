<script>
	// Machines that never booted from here: what is in the network now, or a MAC that somebody types. The server cannot tell
	// a PC from a phone, so nothing is added by itself. It stays open: several can be added.
	import { api } from '#lib/api.js';
	import { ago, matches } from '#lib/format.js';
	import { focusError, plain, submit } from '#lib/form.js';
	import { data, reloadClients, run } from '#lib/store.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { toast } from 'svelte-sonner';
	import CheckIcon from '@lucide/svelte/icons/check';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import RefreshIcon from '@lucide/svelte/icons/refresh-cw';

	let { open = $bindable(false) } = $props();
	const MANY = 10;
	let devices = $state([]), network = $state(''), search = $state('');
	let searching = $state(false), failed = $state('');
	let mac = $state(''), name = $state(''), errors = $state({}), saving = $state(false);
	let form = $state(null), content = $state(null);

	let asks = 0; // an answer to a dialog that was closed since is dropped
	async function find() {
		const ask = ++asks;
		searching = true;
		failed = '';
		try {
			const found = await api.post('/clients/find');
			if (ask !== asks) return;
			({ devices, network } = found);
		} catch (e) {
			if (ask !== asks) return;
			failed = e.message;
		}
		searching = false;
	}
	$effect(() => {
		if (!open) return;
		devices = [];
		network = search = mac = name = '';
		errors = {};
		find();
		return () => asks++;
	});

	const added = (d) => data.clients.some((c) => c.mac === d.mac || c.macs.includes(d.mac));
	const found = $derived(devices.filter((d) => matches(search, d.hostname, '', [d.maker, d.ip, d.mac])));
	const add = (d) => run(() => api.post('/clients', { mac: d.mac }));
	async function addTyped(ev) {
		ev.preventDefault();
		saving = true;
		const wrong = await submit(() => api.post('/clients', { mac, name }));
		saving = false;
		errors = wrong ?? {};
		if (wrong) return focusError(form);
		toast.success(`${name.trim() || mac.trim()} added`);
		mac = name = '';
		reloadClients();
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		bind:ref={content}
		class="sm:max-w-lg"
		onOpenAutoFocus={(ev) => {
			ev.preventDefault(); // on a phone the keyboard would cover the list
			content.focus();
		}}
	>
		<Dialog.Header>
			<Dialog.Title>Add machine</Dialog.Title>
			<Dialog.Description>What is in the network now, phones and TVs too. Is it a laptop? Plug in its cable first: over Wi-Fi it has another MAC.</Dialog.Description>
		</Dialog.Header>
		{#if devices.length > MANY}
			<Input type="search" bind:value={search} class="max-sm:h-11" placeholder="Name, maker or address" aria-label="Search" autocomplete="off" spellcheck="false" />
		{/if}
		<!-- one height, so that the dialog does not move while you type or it searches -->
		<div class="@container -mx-4 overflow-hidden border-y">
			<div class="h-[min(20rem,40dvh)] [scrollbar-width:thin] overflow-x-hidden overflow-y-auto" aria-busy={searching}>
				<div class="ml-4 w-[calc(100cqw-2rem)]">
					{#if failed}
						<p class="text-destructive py-8 text-center text-sm break-words" role="alert">{failed}</p>
					{:else if searching && !devices.length}
						<p class="text-muted-foreground flex items-center justify-center gap-2 py-8 text-sm" role="status"><Spinner /> Searching the network</p>
					{:else}
						<Item.Group class="gap-0">
							{#each found as d (d.mac)}
								{@const there = added(d)}
								{@const gone = Date.now() - Date.parse(d.last_seen) > 60_000}
								<Item.Root role="listitem" class="flex-nowrap rounded-none border-x-0 px-0 not-last:border-b-border">
									<Item.Content class="min-w-0">
										<Item.Title class="break-all">{d.hostname || d.maker || 'Unknown'}</Item.Title>
										<Item.Description class="line-clamp-none text-xs break-words">
											{[d.hostname && d.maker, d.ip, d.mac, gone && `seen ${ago(d.last_seen)}`].filter(Boolean).join(' · ')}
										</Item.Description>
									</Item.Content>
									<!-- aria-disabled, not disabled: that would take the focus away -->
									<Button
										variant={there ? 'ghost' : 'outline'}
										size="sm"
										class="phone:h-11 w-20 {there ? 'text-success hover:text-success pointer-events-none' : ''}"
										aria-disabled={there}
										aria-label="{there ? 'Added' : 'Add'}: {d.hostname || d.maker || d.mac}"
										onclick={() => !there && add(d)}
									>
										{#if there}<CheckIcon /> Added{:else}<PlusIcon /> Add{/if}
									</Button>
								</Item.Root>
							{:else}
								<p class="text-muted-foreground py-8 text-center text-sm">{devices.length ? 'Nothing found.' : 'Nothing else is in the network. Is the machine on?'}</p>
							{/each}
						</Item.Group>
					{/if}
				</div>
			</div>
		</div>
		<div class="flex items-center justify-between gap-2">
			<p class="text-muted-foreground min-w-0 text-xs">{network && `Searched: ${network}`}</p>
			<Button variant="outline" size="sm" class="phone:h-11" loading={searching} onclick={find}><RefreshIcon /> Search again</Button>
		</div>
		<form novalidate class="grid gap-2 border-t pt-4" onsubmit={addTyped} bind:this={form}>
			<p class="text-sm font-medium">Is it off? Type its MAC</p>
			<div class="grid gap-2 sm:grid-cols-[1fr_1fr_auto]">
				<Input bind:value={mac} oninput={() => (errors = {})} class="phone:h-11 font-mono" placeholder="52:54:00:12:34:56" aria-label="MAC" aria-invalid={!!errors.mac} {...plain} />
				<Input bind:value={name} maxlength={64} class="phone:h-11" placeholder="Name, optional" aria-label="Name" {...plain} />
				<Button type="submit" variant="outline" class="phone:h-11" loading={saving} disabled={!mac.trim()}><PlusIcon /> Add</Button>
			</div>
			{#if errors.mac}<Field.Error>{errors.mac}</Field.Error>{/if}
		</form>
	</Dialog.Content>
</Dialog.Root>
