<script>
	// Machines that never booted from here: what is known already, what a search adds to it, or a MAC that somebody types. It
	// searches as long as it is open and somebody can see it. The server cannot tell a PC from a phone, so nothing is added by
	// itself. It stays open: several can be added.
	import { goto } from '$app/navigation';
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
	import ArrowRightIcon from '@lucide/svelte/icons/arrow-right';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import SearchIcon from '@lucide/svelte/icons/search';

	let { open = $bindable(false) } = $props();
	let devices = $state([]), network = $state(''), part = $state(false), search = $state('');
	let looking = $state(false), searching = $state(false), searched = $state(false), failed = $state('');
	let mac = $state(''), name = $state(''), errors = $state({}), saving = $state(false);
	let form = $state(null), content = $state(null);

	let asks = 0; // an answer to a dialog that was closed since is dropped
	let next = 0; // when it searches again. The server decides, and sends nothing more often, however many ask
	let used = false; // somebody was at the list: from then on no row moves, new ones come at its end
	async function find(all, now = false) {
		const ask = ++asks;
		if (all) next = Date.now() + 30_000;
		looking = true;
		searching = all;
		failed = '';
		try {
			const found = await (all ? api.post : api.get)(`/clients/find${now ? '?now=1' : ''}`);
			if (ask !== asks) return;
			const there = new Map(found.devices.map((d) => [d.mac, d])), had = new Set(devices.map((d) => d.mac));
			devices = used || searched
				? [...devices.map((d) => there.get(d.mac) ?? d), ...found.devices.filter((d) => !had.has(d.mac))]
				: [...found.devices, ...devices.filter((d) => !there.has(d.mac))];
			({ network, part } = found);
			if (all) next = Date.now() + found.again;
			searched ||= all;
		} catch (e) {
			if (ask !== asks) return;
			failed = e.message;
		}
		looking = searching = false;
	}
	$effect(() => {
		if (!open) return;
		devices = [];
		network = search = mac = name = '';
		errors = {};
		searched = used = false;
		next = 0;
		let closed = false;
		const due = () => closed || looking || document.hidden || Date.now() < next || find(true);
		find(false).then(due);
		const timer = setInterval(due, 1000);
		return () => {
			closed = true;
			clearInterval(timer);
			asks++;
		};
	});

	const kinds = { netboot: 'Asked for network boot', windows: 'Windows', android: 'Android', random: 'Random MAC', router: 'Router' };
	const added = (d) => data.clients.find((c) => c.mac === d.mac || c.macs.includes(d.mac));
	const show = (mac) => goto(`/clients/${mac}`); // for its name and its next boot
	const found = $derived(devices.filter((d) => matches(search, d.hostname, '', [d.maker, d.ip, d.mac])));
	const add = (d) => run(() => api.post('/clients', { mac: d.mac }));
	async function addTyped(ev) {
		ev.preventDefault();
		saving = true;
		const wrong = await submit(() => api.post('/clients', { mac, name }));
		saving = false;
		errors = wrong ?? {};
		if (wrong) return focusError(form);
		const key = mac.toLowerCase().replace(/[^0-9a-f]/g, '').match(/../g).join(':');
		toast.success(`${name.trim() || key} added`, { action: { label: 'Open', onClick: () => show(key) } });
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
			<Dialog.Description>Likely PCs come first. Is it a laptop? Plug in its cable first: over Wi-Fi it has another MAC.</Dialog.Description>
		</Dialog.Header>
		<!-- always there: it would move the list when it comes with the eleventh device -->
		<Input type="search" bind:value={search} class="max-sm:h-11" placeholder="Name, maker or address" aria-label="Search the list" autocomplete="off" spellcheck="false" />
		<!-- one height, so that the dialog does not move while you type or it searches -->
		<div class="@container -mx-4 overflow-hidden border-y">
			<div
				class="h-[min(20rem,40dvh)] [scrollbar-width:thin] overflow-x-hidden overflow-y-auto"
				aria-busy={looking}
				onpointermovecapture={() => (used = true)}
				onpointerdowncapture={() => (used = true)}
				onfocusincapture={() => (used = true)}
			>
				<div class="ml-4 w-[calc(100cqw-2rem)]">
					{#if failed && !devices.length}
						<p class="text-destructive py-8 text-center text-sm break-words" role="alert">{failed}</p>
					{:else if looking && !devices.length}
						<p class="text-muted-foreground flex items-center justify-center gap-2 py-8 text-sm" role="status"><Spinner /> {searching ? 'Searching the network' : 'Loading'}</p>
					{:else}
						<Item.Group class="gap-0">
							{#each found as d (d.mac)}
								{@const there = added(d)}
								{@const gone = Date.now() - Date.parse(d.last_seen) > 60_000}
								<Item.Root role="listitem" class="flex-nowrap rounded-none border-x-0 px-0 not-last:border-b-border">
									<Item.Content class="min-w-0">
										<Item.Title class="break-all">{d.hostname || d.maker || 'Unknown'}</Item.Title>
										<Item.Description class="line-clamp-none text-xs break-words">
											{[kinds[d.kind], d.hostname && d.maker, d.ip, d.mac, gone && `seen ${ago(d.last_seen)}`].filter(Boolean).join(' · ')}
										</Item.Description>
									</Item.Content>
									<!-- one button for both, so that it keeps the focus; the second half of a double click opens nothing -->
									<Button
										variant={there ? 'secondary' : 'outline'}
										size="sm"
										class="phone:h-11 w-20"
										aria-label="{there ? 'Added, open' : 'Add'}: {d.hostname || d.maker || d.mac}"
										onclick={(ev) => (there ? ev.detail < 2 && show(there.mac) : add(d))}
									>
										{#if there}Open <ArrowRightIcon />{:else}<PlusIcon /> Add{/if}
									</Button>
								</Item.Root>
							{:else}
								<p class="text-muted-foreground py-8 text-center text-sm">{devices.length ? 'Nothing found.' : searched ? 'Nothing else is in the network. Is the machine on?' : 'Nothing known yet.'}</p>
							{/each}
						</Item.Group>
					{/if}
				</div>
			</div>
		</div>
		<div class="flex items-center justify-between gap-2">
			{#if failed && devices.length}<p class="text-destructive min-w-0 text-xs break-words" role="alert">{failed}</p>
			{:else}<p class="text-muted-foreground min-w-0 text-xs">{network && `While this is open, PXEChamp asks each address in ${network} every 30 seconds.${part ? ' Your network is larger: for other machines type the MAC.' : ''}`}</p>{/if}
			<Button variant="outline" size="sm" class="phone:h-11" loading={searching} onclick={() => find(true, true)}><SearchIcon /> Search</Button>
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
