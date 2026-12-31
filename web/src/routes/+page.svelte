<script>
	// Machines, the start page: the machines that booted from the network or that somebody added, what they booted,
	// and what each boots next time. Kept current by the client events of the store.
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api.js';
	import { data, load, reloadClients } from '#lib/store.svelte.js';
	import { ago, clientName, installStates, matches, nextProblem, sleeps, sortClients } from '#lib/format.js';
	import { prefs, setPref } from '#lib/prefs.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import AddMachine from '#lib/AddMachine.svelte';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import NextBoot, { choicesOfAll, chosen as nextOf, MENU, save, undo } from '#lib/NextBoot.svelte';
	import NextBootToast from '#lib/NextBootToast.svelte';
	import SearchSelect from '#lib/SearchSelect.svelte';
	import ZeroTouch from '#lib/ZeroTouch.svelte';
	import ArrowUpIcon from '@lucide/svelte/icons/arrow-up';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import MonitorIcon from '@lucide/svelte/icons/monitor';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	// "2 min ago" moves on
	$effect(() => {
		const tick = setInterval(reloadClients, 60_000);
		return () => clearInterval(tick);
	});

	// a click on a column sorts by it, the next one turns that around
	const columns = { name: 'Machine', address: 'Address', boot: 'Last boot', next: 'Next boot' };
	const by = $derived(prefs.sort.replace('-', '')), down = $derived(prefs.sort[0] === '-');
	const sortBy = (column) => setPref('sort', (column === by ? !down : column === 'boot') ? `-${column}` : column);

	// no row moves while a field is in use, that would take its focus, or while one selects. New ones come last
	let inUse = $state(false), selecting = $state(false);
	let order = [], orderedBy;
	const place = (c) => (order.indexOf(c.mac) + 1 || order.length + 1);
	const clients = $derived.by(() => {
		if ((inUse || selecting) && orderedBy === prefs.sort) return data.clients.toSorted((a, b) => place(a) - place(b));
		const sorted = sortClients(data.clients, prefs.sort);
		order = sorted.map((c) => c.mac);
		orderedBy = prefs.sort;
		return sorted;
	});

	// many machines: a search, and only the first ones
	const MANY = 10, FIRST = 50;
	let search = $state(''), all = $state(false);
	const found = $derived(clients.filter((c) => matches(search, clientName(c), '', [c.hostname, c.model, c.serial, c.maker, c.mac, ...c.macs, c.ip, c.notes])));
	const shown = $derived(all ? found : found.slice(0, FIRST));
	const old = (c) => Date.now() - Date.parse(c.last_seen) > 30 * 86400_000;

	let adding = $state(false);

	// Select: what one does with several at once. Only what the list shows counts
	const picked = new SvelteSet(); // MACs
	const chosen = $derived(selecting ? shown.filter((c) => picked.has(c.mac)) : []);
	let last = ''; // the MAC clicked last: with Shift all from there get the same
	function pick(c, shift) {
		const on = !picked.has(c.mac), to = shown.indexOf(c), from = shift ? shown.findIndex((o) => o.mac === last) : -1;
		for (const { mac } of from < 0 ? [c] : shown.slice(Math.min(from, to), Math.max(from, to) + 1)) on ? picked.add(mac) : picked.delete(mac);
		last = c.mac;
	}
	// the box would turn itself over, and nothing else
	const onSpace = (ev) => ev.key === ' ' && (ev.preventDefault(), ev.currentTarget.click());
	function pickAll(ev) {
		ev.preventDefault(); // the box only shows it
		const all = chosen.length === shown.length;
		for (const { mac } of shown) all ? picked.delete(mac) : picked.add(mac);
	}
	function endSelect() {
		selecting = false;
		picked.clear();
		last = '';
	}
	// before a popup gets the key and is gone
	function onkeydowncapture(ev) {
		if (ev.key !== 'Escape' || !selecting || document.querySelector(':is([role=dialog], [role=menu], [role=listbox])[data-state=open]')) return;
		if (search && ev.target.type === 'search') search = '';
		else endSelect();
	}

	const count = (n) => `${n} machine${n === 1 ? '' : 's'}`;
	const names = (list) => list.slice(0, 5).map((c) => c.name || c.hostname || c.model || c.mac).join(', ') + (list.length > 5 ? ` and ${list.length - 5} more` : '');
	let busy = $state('');
	// act for each of list, then one toast: done(who) are its text and options. of: how many were selected
	async function forEach(label, list, act, done, { of = list.length, inTurn = false } = {}) {
		busy = label;
		const failed = [];
		const one = (c) => act(c).catch((e) => failed.push({ c, e }));
		if (inTurn) for (const c of list) await one(c);
		else await Promise.all(list.map(one));
		await load().catch(() => {});
		busy = '';
		if (failed.some(({ e }) => e.status === 401)) return; // the login shows instead
		const well = list.length - failed.length;
		const [text, options] = done(well === of ? count(of) : `${well} of ${count(of)}`);
		if (!failed.length) return toast.success(text, options);
		const why = Object.entries(Object.groupBy(failed, ({ e }) => e.message)).map(([text, of]) => `${names(of.map(({ c }) => c))}: ${text}`);
		toast.warning(text, { ...options, description: why.join('. '), duration: 10_000 });
	}

	// the head has a line below it once it sticks: 1px of it is out of sight then
	let stuck = $state(false);
	function watchStuck(node) {
		const io = new IntersectionObserver(([e]) => (stuck = e.intersectionRatio < 1 && e.boundingClientRect.top < 0), { threshold: [1] });
		io.observe(node);
		return () => io.disconnect();
	}

	let installing = $state(false), deleting = $state(false), doomed = $state.raw([]);
	let choosing = $state(false), field = $state(null); // on a phone the list of Next boot has the head for itself
	function openNext(ev) {
		if (!choosing) return;
		ev.preventDefault();
		const input = field.querySelector('input');
		input.focus();
		input.click(); // as a finger does
	}
	function setNext(id) {
		choosing = false;
		const t = choicesOfAll(chosen).find((t) => t.value === id);
		const list = t.who.filter((c) => nextOf(c) !== id);
		const options = list.length ? undo(list, id) : {};
		forEach('Next boot', list, (c) => save(c, t), (machine) => [NextBootToast, { componentProps: { machine, image: t.label, variant: t.variant }, ...options }], { of: chosen.length });
	}
	const asleep = $derived(chosen.filter(sleeps));
	// one after the other: 20 power supplies at the same moment are a lot
	let woke = $state(false); // for 5 s, as on the page of a machine
	function wake() {
		woke = true;
		setTimeout(() => (woke = false), 5000);
		forEach('Wake up', asleep, (c) => api.post(`/v1/machines/${c.mac}/wake`), (who) => [`Waking up ${who}`], { of: chosen.length, inTurn: true });
	}
	async function remove() {
		await forEach('Delete', doomed, (c) => api.del(`/clients/${c.mac}`).then(() => picked.delete(c.mac)), (who) => [`${who} deleted`]);
		if (!picked.size) endSelect();
	}
	const actions = $derived([
		...(data.settings?.zero_touch ? [{ label: 'Install', n: chosen.length, variant: 'default', run: () => (installing = true) }] : []),
		{ label: 'Next boot', n: chosen.length, run: () => (choosing = true) },
		{ label: 'Wake up', n: asleep.length, run: wake },
		{ label: 'Delete', n: chosen.length, variant: 'destructive', run: () => ((doomed = chosen), (deleting = true)) }
	]);

	// how an installation goes
	const ends = { done: 'Installed', failed: 'Installation failed' };
	const going = (c) => ends[c.install?.state] ?? (installStates[c.install?.state] ? `${installStates[c.install.state]}${c.install.percent ? `, ${c.install.percent} %` : ''}` : '');

	// a triangle next to the image; the client's page says more
	const warnings = { broken: 'Boot failed', skipped: 'Skipped' };
</script>

{#snippet allBox()}
	<Checkbox aria-label="Select all" checked={!!shown.length && chosen.length === shown.length} indeterminate={!!chosen.length && chosen.length < shown.length} onclick={pickAll} onkeydown={onSpace} />
{/snippet}

{#snippet nextBoot(rest = {})}
	{@const items = choicesOfAll(chosen)}
	<!-- what all of them have already -->
	{@const value = items.find((t) => chosen.every((c) => nextOf(c) === t.value))?.value ?? ''}
	<SearchSelect {items} {value} onpick={setNext} onclear={value && value !== MENU && (() => setNext(MENU))} clearLabel="Take back the next boot of {count(chosen.length)}" placeholder={chosen.length ? 'Mixed' : 'Next boot'} title="Next boot" aria-label="Next boot of {count(chosen.length)}" disabled={!chosen.length} class={['phone:h-11 transition-none', value === MENU && 'has-[input[aria-expanded=false]]:text-muted-foreground']} {...rest} />
{/snippet}

{#snippet head(column, width)}
	<Table.Head class={width} aria-sort={column === by ? (down ? 'descending' : 'ascending') : undefined}>
		{#if selecting && column === 'name'}<span class="mr-2 inline-flex align-middle">{@render allBox()}</span>{/if}
		<button
			type="button"
			class="hover:text-muted-foreground focus-visible:ring-ring/50 phone:h-11 -mx-1 inline-flex cursor-pointer items-center gap-1 rounded-sm px-1 outline-none focus-visible:ring-3"
			title="Sort by {columns[column].toLowerCase()}"
			onclick={() => sortBy(column)}
		>
			{columns[column]}
			{#if column === by}<ArrowUpIcon class={['size-3.5 transition-transform duration-200 motion-reduce:transition-none', down && 'rotate-180']} />{/if}
		</button>
	</Table.Head>
{/snippet}

<svelte:head><title>Machines · PXEChamp</title></svelte:head>

<svelte:window {onkeydowncapture} />

<ConfirmDialog bind:open={deleting} title="Delete {count(doomed.length)}?" keep="Cancel" onconfirm={remove}>
	{names(doomed)}. What PXEChamp knows about {doomed.length === 1 ? 'it' : 'them'} is deleted.
</ConfirmDialog>
<ZeroTouch bind:open={installing} machines={chosen} ondone={endSelect} />
{#if data.loaded}
	<AddMachine bind:open={adding} />
	<!-- while one selects, the head with the buttons stays in sight -->
	<Card.Root class={selecting && 'overflow-visible'}>
		<Card.Header {@attach selecting && watchStuck} class={selecting && ['bg-card sticky top-[-1px] z-20 -mt-(--card-spacing) -mb-3 pt-(--card-spacing) pb-3 max-sm:gap-0', stuck && 'rounded-none shadow-[0_1px_0_var(--color-border)]']}>
			<Card.Title class={[selecting && 'max-sm:hidden', choosing && 'max-md:hidden']}>Machines</Card.Title>
			{#if selecting}
				<!-- a phone has no head of the table -->
				<label class={['flex min-h-11 items-center gap-2 sm:hidden', choosing && 'hidden']}>{@render allBox()} {chosen.length} selected</label>
			{/if}
			{#if choosing}
				<!-- its list opens when the menu is gone, and without the keyboard the buttons are back -->
				<div
					bind:this={field}
					class="col-span-full md:hidden"
					onfocusout={(ev) => (choosing = ev.currentTarget.contains(ev.relatedTarget))}
				>
					{@render nextBoot({ onclose: () => (choosing = false) })}
				</div>
			{/if}
			<Card.Action class={['flex items-center gap-2', choosing && 'max-md:hidden']}>
				{#if selecting}
					<span class="text-muted-foreground mr-1 text-sm max-sm:hidden">{chosen.length} selected</span>
					<!-- inert while another one works: grey for that moment would only flicker -->
					{#each actions as { label, n, variant = 'outline', run } (label)}
						{#if label === 'Next boot'}
							<div class="w-34 max-md:hidden lg:w-52" inert={!!busy}>{@render nextBoot()}</div>
						{:else}
							<Button {variant} class="phone:h-11 max-md:hidden" title={n < chosen.length ? `${n} of ${chosen.length}` : undefined} disabled={!n} inert={!!busy} loading={busy === label || (woke && run === wake)} onclick={run}>{label}</Button>
						{/if}
					{/each}
					<DropdownMenu.Root>
						<DropdownMenu.Trigger>
							{#snippet child({ props })}<Button {...props} variant="outline" class="phone:h-11 md:hidden" disabled={!chosen.length || !!busy} loading={!!busy}>Actions <ChevronDownIcon /></Button>{/snippet}
						</DropdownMenu.Trigger>
						<DropdownMenu.Content align="end" class="w-44" onCloseAutoFocus={openNext}>
							{#each actions as { label, n, variant, run } (label)}
								{#if variant === 'destructive'}<DropdownMenu.Separator />{/if}
								<DropdownMenu.Item variant={variant === 'destructive' ? variant : 'default'} class="phone:min-h-11" disabled={!n || (woke && run === wake)} onSelect={run}>{label}{#if n && n < chosen.length}<span class="text-muted-foreground ml-auto text-xs">{n} of {chosen.length}</span>{/if}</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Content>
					</DropdownMenu.Root>
				{/if}
				{#if data.clients.length}<Button variant="outline" class="phone:h-11" onclick={() => (selecting ? endSelect() : (selecting = true))}>{selecting ? 'Cancel' : 'Select'}</Button>{/if}
				{#if !selecting}<Button variant="outline" class="phone:h-11" onclick={() => (adding = true)}><PlusIcon /> Add machine</Button>{/if}
			</Card.Action>
		</Card.Header>
		<Card.Content>
			{#if data.clients.length > MANY}
				<Input type="search" bind:value={search} class="phone:h-11 mb-3 sm:max-w-72" placeholder="Search" aria-label="Search" autocomplete="off" spellcheck="false" />
			{/if}
			{#if data.clients.length > 1}
				<!-- a phone has no header to click -->
				<div class="mb-1 flex gap-2 sm:hidden">
					<Select.Root type="single" value={by} onValueChange={(v) => v && v !== by && sortBy(v)}>
						<Select.Trigger class="phone:h-11! min-w-0 flex-1" aria-label="Sort by">Sorted by {columns[by].toLowerCase()}</Select.Trigger>
						<Select.Content>
							{#each Object.entries(columns) as [value, label] (value)}<Select.Item {value} {label} class="phone:min-h-11" />{/each}
						</Select.Content>
					</Select.Root>
					<Button variant="outline" size="icon" class="phone:size-11" aria-label="Turn the order around" onclick={() => sortBy(by)}>
						<ArrowUpIcon class={['transition-transform duration-200 motion-reduce:transition-none', down && 'rotate-180']} />
					</Button>
				</div>
			{/if}
			{#if found.length}
				<!-- below lg the address is below the name, below sm the rows stack and there is no header;
				     -mx-2: a row's hover is wider than its text -->
				<div class="-mx-2">
					<Table.Root class="table-fixed max-sm:block">
						<Table.Header class="max-sm:hidden">
							<Table.Row class="hover:bg-transparent">
								<!-- below lg just wide enough for a MAC and an IP in one line -->
								{@render head('name', 'w-56 lg:w-auto')}
								{@render head('address', 'w-40 max-lg:hidden')}
								{@render head('boot')}
								{@render head('next', 'w-52 md:w-64 lg:w-72')}
							</Table.Row>
						</Table.Header>
						<Table.Body class="max-sm:block" onfocusin={() => (inUse = true)} onfocusout={() => (inUse = false)}>
							{#each shown as c (c.mac)}
								{@const warning = warnings[c.last?.result] ?? (c.hwtest?.failures.length ? 'Hardware test failed' : '')}
								{@const ip = c.ip || '0.0.0.0'}
								<!-- the model, or for an unknown machine the maker of its network card -->
								{@const what = c.name ? c.hostname || c.model : c.hostname ? c.model : !c.model && c.maker}
								<!-- the name's link covers the row (after:), what else can be used lies above it (z-10) -->
								<Table.Row data-state={picked.has(c.mac) ? 'selected' : undefined} onclick={(ev) => selecting && pick(c, ev.shiftKey)} class="{old(c) ? 'text-muted-foreground' : ''} {selecting ? 'cursor-pointer select-none' : ''} relative has-aria-expanded:bg-transparent max-sm:flex max-sm:flex-col max-sm:gap-2.5 max-sm:px-2 max-sm:py-2.5">
									<Table.Cell class="py-2.5 whitespace-normal max-sm:p-0 max-sm:pr-6">
										<p class="flex items-center font-medium">
											{#if selecting}
												<!-- it only shows it: the click goes on to the row -->
												<Checkbox class="mr-3" aria-label="Select {clientName(c)}" checked={picked.has(c.mac)} onclick={(ev) => ev.preventDefault()} onkeydown={onSpace} />
											{/if}
											<a href="/clients/{c.mac}" inert={selecting} class="truncate after:ring-ring/50 outline-none after:absolute after:inset-0 after:rounded-sm focus-visible:after:ring-3 focus-visible:after:ring-inset"><span class="relative z-10" title={clientName(c)}>{clientName(c)}</span></a>
										</p>
										<!-- above the name's link for its title, so it is the same link once more -->
										{#if what}<p class={['text-muted-foreground truncate text-xs max-lg:hidden', selecting && 'pl-7']}><a href="/clients/{c.mac}" inert={selecting} title={what} tabindex="-1" class="relative z-10">{what}</a></p>{/if}
										<p class={['text-muted-foreground text-xs lg:hidden', selecting && 'pl-7']}>{c.mac} · {ip}</p>
									</Table.Cell>
									<Table.Cell class="py-2.5 max-lg:hidden">
										<p>{ip}</p>
										<p class="text-muted-foreground font-mono text-xs">{c.mac}</p>
									</Table.Cell>
									<Table.Cell class="py-2.5 whitespace-normal max-sm:p-0">
										{#if c.last}
											<div class="flex items-center gap-1.5">
												<p class="truncate">{c.last.label}</p>
												{#if warning}
													<Tooltip.Root>
														<Tooltip.Trigger class="text-warning relative z-10 inline-flex shrink-0" aria-label={warning}>
															<TriangleAlertIcon class="size-4" />
														</Tooltip.Trigger>
														<Tooltip.Content>{warning}</Tooltip.Content>
													</Tooltip.Root>
												{/if}
											</div>
											<p class="text-muted-foreground text-xs">
												{going(c) || (c.screen ? 'boot menu open' : `${c.last.result === 'loading' ? 'loading, ' : ''}${ago(c.last.at)}`)}
											</p>
										{:else if c.added}
											<p class="text-muted-foreground">Not booted yet</p>
											<p class="text-muted-foreground text-xs">added {ago(c.last_seen)}</p>
										{:else}
											<!-- the menu tells its IP -->
											<p class="text-muted-foreground">{c.ip ? 'Menu shown' : 'Boot started'}</p>
											<p class="text-muted-foreground text-xs">{ago(c.last_seen)}</p>
										{/if}
									</Table.Cell>
									<Table.Cell class="py-2.5 pr-12 whitespace-normal max-sm:p-0">
										<!-- with a mouse the box does not show, so its text stands below the heading -->
										<div inert={selecting} class="relative z-10 flex items-center gap-2 sm:[@media(hover:hover)]:-ml-2.75">
											<span class="text-muted-foreground text-xs sm:hidden">Next</span>
											<NextBoot {c} quiet />
										</div>
										{#if c.plan}<p class="text-muted-foreground mt-1 truncate text-xs">Installs {c.plan.system} by itself</p>
										{:else if c.stopped}<p class="text-destructive mt-1 text-xs">Did not install itself: {c.stopped}</p>{/if}
										{#if c.next?.problem}<p class="text-warning mt-1 text-xs sm:hidden">{nextProblem(c)}</p>{/if}
										{#if !selecting}<ChevronRightIcon class="text-muted-foreground pointer-events-none absolute top-3 right-2 size-4 sm:top-1/2 sm:-translate-y-1/2" />{/if}
									</Table.Cell>
								</Table.Row>
							{/each}
						</Table.Body>
					</Table.Root>
				</div>
				{#if shown.length < found.length}
					<Button variant="outline" class="phone:h-11 mt-3 w-full" onclick={() => (all = true)}>Show all {found.length}</Button>
				{/if}
			{:else if data.clients.length}
				<p class="text-muted-foreground py-8 text-center text-sm">Nothing found.</p>
			{:else}
				<Empty.Root>
					<Empty.Header>
						<Empty.Media variant="icon"><MonitorIcon /></Empty.Media>
						<Empty.Title>No machines yet</Empty.Title>
						<Empty.Description>Boot a machine from the network, or add one here.</Empty.Description>
					</Empty.Header>
				</Empty.Root>
			{/if}
		</Card.Content>
	</Card.Root>
{/if}
