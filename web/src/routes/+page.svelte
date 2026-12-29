<script>
	// Machines, the start page: the machines that booted from the network or that somebody added, what they booted,
	// and what each boots next time. Kept current by the client events of the store.
	import { data, reloadClients } from '#lib/store.svelte.js';
	import { ago, clientName, matches, nextProblem } from '#lib/format.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import AddMachine from '#lib/AddMachine.svelte';
	import NextBoot from '#lib/NextBoot.svelte';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import MonitorIcon from '@lucide/svelte/icons/monitor';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	// "2 min ago" moves on
	$effect(() => {
		const tick = setInterval(reloadClients, 60_000);
		return () => clearInterval(tick);
	});

	// the last seen comes first, but no row moves while a field is in use: that would take its focus
	let inUse = $state(false);
	let order = [];
	const clients = $derived.by(() => {
		if (inUse) return data.clients.toSorted((a, b) => order.indexOf(a.mac) - order.indexOf(b.mac));
		order = data.clients.map((c) => c.mac);
		return data.clients;
	});

	// many machines: a search, and first only the newest
	const MANY = 10, FIRST = 50;
	let search = $state(''), all = $state(false);
	const found = $derived(clients.filter((c) => matches(search, clientName(c), '', [c.hostname, c.model, c.serial, c.maker, c.mac, ...c.macs, c.ip, c.notes])));
	const shown = $derived(all ? found : found.slice(0, FIRST));
	const old = (c) => Date.now() - Date.parse(c.last_seen) > 30 * 86400_000;

	let adding = $state(false);

	// a triangle next to the image; the client's page says more
	const warnings = { broken: 'Boot failed', skipped: 'Skipped' };
</script>

<svelte:head><title>Machines · PXEChamp</title></svelte:head>

{#if data.loaded}
	<AddMachine bind:open={adding} />
	<Card.Root>
		<Card.Header>
			<Card.Title>Machines</Card.Title>
			<Card.Action><Button variant="outline" class="phone:h-11" onclick={() => (adding = true)}><PlusIcon /> Add machine</Button></Card.Action>
		</Card.Header>
		<Card.Content>
			{#if data.clients.length > MANY}
				<Input type="search" bind:value={search} class="phone:h-11 mb-3 sm:max-w-72" placeholder="Search" aria-label="Search" autocomplete="off" spellcheck="false" />
			{/if}
			{#if found.length}
				<!-- below lg the address is below the name, below sm the rows stack and there is no header;
				     -mx-2: a row's hover is wider than its text -->
				<div class="-mx-2">
					<Table.Root class="table-fixed max-sm:block">
						<Table.Header class="max-sm:hidden">
							<Table.Row class="hover:bg-transparent">
								<!-- below lg just wide enough for a MAC and an IP in one line -->
								<Table.Head class="w-56 lg:w-auto">Machine</Table.Head>
								<Table.Head class="w-40 max-lg:hidden">Address</Table.Head>
								<Table.Head>Last boot</Table.Head>
								<Table.Head class="w-52 md:w-64 lg:w-72">Next boot</Table.Head>
							</Table.Row>
						</Table.Header>
						<Table.Body class="max-sm:block" onfocusin={() => (inUse = true)} onfocusout={() => (inUse = false)}>
							{#each shown as c (c.mac)}
								{@const warning = warnings[c.last?.result] ?? (c.hwtest?.failures.length ? 'Hardware test failed' : '')}
								{@const ip = c.ip || '0.0.0.0'}
								<!-- the model, or for an unknown machine the maker of its network card -->
								{@const what = c.name ? c.hostname || c.model : c.hostname ? c.model : !c.model && c.maker}
								<!-- the name's link covers the row (after:), what else can be used lies above it (z-10) -->
								<Table.Row class="{old(c) ? 'text-muted-foreground' : ''} relative has-aria-expanded:bg-transparent max-sm:flex max-sm:flex-col max-sm:gap-2.5 max-sm:px-2 max-sm:py-2.5">
									<Table.Cell class="py-2.5 whitespace-normal max-sm:p-0 max-sm:pr-6">
										<p class="flex font-medium">
											<a href="/clients/{c.mac}" class="truncate after:ring-ring/50 outline-none after:absolute after:inset-0 after:rounded-sm focus-visible:after:ring-3 focus-visible:after:ring-inset"><span class="relative z-10" title={clientName(c)}>{clientName(c)}</span></a>
										</p>
										<!-- above the name's link for its title, so it is the same link once more -->
										{#if what}<p class="text-muted-foreground truncate text-xs max-lg:hidden"><a href="/clients/{c.mac}" title={what} tabindex="-1" class="relative z-10">{what}</a></p>{/if}
										<p class="text-muted-foreground text-xs lg:hidden">{c.mac} · {ip}</p>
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
												{c.last.result === 'loading' ? 'loading, ' : ''}{ago(c.last.at)}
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
										<div class="relative z-10 flex items-center gap-2 sm:[@media(hover:hover)]:-ml-2.75">
											<span class="text-muted-foreground text-xs sm:hidden">Next</span>
											<NextBoot {c} quiet />
										</div>
										{#if c.next?.problem}<p class="text-warning mt-1 text-xs sm:hidden">{nextProblem(c)}</p>{/if}
										<ChevronRightIcon class="text-muted-foreground pointer-events-none absolute top-3 right-2 size-4 sm:top-1/2 sm:-translate-y-1/2" />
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
