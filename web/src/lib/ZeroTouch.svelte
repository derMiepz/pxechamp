<script>
	// Zero touch: installs one or more machines without a question at them. The answers first, then what gets erased, which
	// somebody has to confirm. The server checks all of it (zerotouch.go).
	import { tick, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api.js';
	import { ago, clientName, connected, startsUntil } from '#lib/format.js';
	import { focusError, plain, submit } from '#lib/form.js';
	import { guessKeymap, keymapItems } from '#lib/keymaps.js';
	import { data, load, run, setNextBoot } from '#lib/store.svelte.js';
	import { browserZone } from '#lib/zones.js';
	import SearchSelect from '#lib/SearchSelect.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Select from '#lib/components/ui/select/index.js';

	// machines: those of data.clients that are picked. ondone: all of them may install themselves now
	let { open = $bindable(false), machines, ondone } = $props();

	let offer = $state(null); // GET /install/plans
	let form = $state(null), rows = $state([]); // rows: one for each machine
	let errors = $state({}), review = $state(false), armed = $state(false), busy = $state(false), start = $state(true);
	let element = $state(null), arming;

	const system = $derived(offer?.systems.find((s) => `${s.next} ${s.image}` === form?.system));
	const windows = $derived(system?.windows);
	const hours = $derived(data.settings?.zero_touch_hours);
	const own = $derived(!!system?.disk); // an answer file: it has all the answers
	const scripts = $derived((!windows && offer?.defaults.scripts) || []);
	const keymaps = $derived(keymapItems(system?.keymaps));
	const shared = $derived(Object.entries(errors).filter(([f]) => !f.includes(' ') && !['user', 'timezone', 'keymap'].includes(f)));

	// the defaults follow the system until somebody picks another zone, or a keyboard that the system has. windows.keymap: that of its language
	const keymap = $derived(
		[form?.keymap, ...(windows ? [offer.defaults.windows?.keymap, windows.keymap] : [offer?.defaults.keymap])].find((k) => system?.keymaps.includes(k)) ?? guessKeymap(system?.keymaps)
	);
	const timezone = $derived.by(() => {
		const saved = windows ? offer.defaults.windows?.timezone : offer?.defaults.timezone;
		return form?.timezone || (offer?.zones.includes(saved) ? saved : browserZone(offer?.zones ?? []));
	});

	// a name for the new system, of what a machine is called
	const plainName = (text) => text.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '');
	const hostname = (text) => plainName(text.split('.')[0]).slice(0, 15).replace(/-+$/, '');
	// those that the other machines have, or get
	const taken = $derived(
		new Set(data.clients.filter((c) => !rows.some((r) => r.mac === c.mac)).flatMap((c) => [c.name, c.hostname, c.plan?.hostname, c.install?.hostname].map((name = '') => plainName(name.split('.')[0]))).filter(Boolean))
	);

	$effect(() => {
		if (open) untrack(begin); // not again when a machine says something
	});
	async function begin() {
		offer = form = null;
		errors = {};
		review = false;
		start = true;
		pattern = '';
		const picked = machines.map((c) => ({ mac: c.mac, arch: c.arch, title: clientName(c), called: hostname(c.name || c.hostname || '') }));
		try {
			offer = await api.get('/install/plans');
		} catch (e) {
			open = false;
			if (e.status !== 401) toast.error(e.message);
			return;
		}
		const first = offer.systems.find((s) => s.image === offer.last && !s.bad) ?? offer.systems.find((s) => !s.bad);
		form = { system: first ? `${first.next} ${first.image}` : '', user: offer.defaults.user, winUser: offer.defaults.windows?.user ?? '', timezone: '', keymap: '', scripts: {} };
		rows = picked; // taken: without them
		const names = new Set();
		rows = picked.map((c, i) => {
			let name = c.called;
			if (!name || names.has(name)) for (let n = i + 1; !name || names.has(name) || taken.has(name); n++) name = `pc-${n}`;
			names.add(name);
			const { disks = [], at = null } = offer.machines[c.mac] ?? {};
			return { ...c, hostname: name, disks, at, disk: only(disks) };
		});
	}

	// a scan that was started here has come in
	const waits = $derived(open && rows.some((r) => !r.disks.length));
	$effect(() => {
		data.clients;
		if (waits)
			api.get('/install/plans').then(({ machines }) => {
				for (const r of rows) if (!r.disks.length && machines[r.mac]?.disks.length) Object.assign(r, machines[r.mac], { disk: only(machines[r.mac].disks) });
			}, () => {});
	});

	// {n} counts the machines, without the names that others have
	let pattern = $state('');
	function rename(text) {
		pattern = text;
		if (!text.trim()) return;
		const named = (n) => (text.includes('{n}') ? text.replaceAll('{n}', n) : `${text}-${n}`);
		let n = 0;
		for (const r of rows) {
			do n++;
			while (taken.has(plainName(named(n))));
			r.hostname = named(n);
			delete errors[`hostname ${r.mac}`];
		}
	}

	const wraps = '*:[span]:last:shrink *:[span]:last:whitespace-normal'; // a long name in an open list, on a phone
	const only = (disks) => (disks.length === 1 && !disks[0].bad ? disks[0].key : ''); // nothing to pick with a single disk
	const diskOf = (r) => r.disks.find((d) => d.key === r.disk);
	const holds = (d) => (d.has ? (d.has.length ? `Holds ${d.has.join(', ')}` : 'Empty') : 'Nobody has looked what is on it');
	const titles = $derived(form ? rows.map((r) => r.title) : machines.map(clientName)); // without those that were left out
	const drop = (r) => ((rows = rows.filter((o) => o !== r)), (errors = {}));

	function send(confirm) {
		const user = windows ? (windows.server ? 'Administrator' : form.winUser || 'user') : form.user || system.image.split('-')[0];
		return submit(() =>
			api.post('/install/plans', {
				confirm,
				next: system.next,
				image: system.image,
				user: user.trim(),
				timezone,
				keymap,
				keys: windows ? '' : offer.defaults.keys,
				scripts: scripts.filter((s) => form.scripts[s.id] ?? s.always).map((s) => s.id),
				machines: rows.map((r) => ({ mac: r.mac, hostname: r.hostname, disk: r.disk, has: diskOf(r)?.has, looked: diskOf(r) && !!diskOf(r).has })) // both as it is shown here
			})
		);
	}
	// a disk was refused: perhaps the machine has said something new about it
	async function again(refused) {
		if (!Object.keys(refused).some((f) => f.startsWith('disk '))) return;
		const { machines } = await api.get('/install/plans').catch(() => ({ machines: {} }));
		for (const r of rows) {
			Object.assign(r, machines[r.mac]);
			if (!diskOf(r)) r.disk = '';
		}
	}
	async function check(ev) {
		ev.preventDefault();
		busy = true;
		const refused = await send(false);
		if (refused) await again(refused);
		busy = false;
		errors = refused ?? {};
		if (refused) return focusError(element);
		review = true;
		armed = false;
		clearTimeout(arming);
		arming = setTimeout(() => (armed = true), 700); // the second click of a double click erases nothing
		await tick();
		element?.querySelector('[data-keep]')?.focus();
	}
	async function confirm() {
		busy = true;
		const refused = await send(true);
		if (refused) {
			await again(refused);
			busy = review = false;
			errors = refused;
			return focusError(element);
		}
		// from the menu at once, those that are off one after the other: 20 power supplies at the same moment are a lot
		const state = (r) => data.clients.find((c) => c.mac === r.mac) ?? {};
		const failed = [];
		const go = (r, how) => api.post(`/v1/machines/${r.mac}/${how}`).catch(() => failed.push(r.title));
		if (start) {
			const menu = rows.filter((r) => state(r).screen).map((r) => go(r, 'now'));
			for (const r of rows.filter((r) => sleeps(state(r)))) await go(r, 'wake');
			await Promise.all(menu);
		}
		busy = open = false;
		await load().catch(() => {});
		if (failed.length) toast.warning(`Start by hand: ${failed.join(', ')}`);
		ondone();
	}

	// it has no connection and starts nothing: it can be woken, as in BootBar.svelte
	const sleeps = (c) => !connected(c) && startsUntil(c) < Date.now();
	// what is in a machine nobody knows yet: the Hardware scan looks
	const scan = $derived(data.entries.find((e) => e.id === 'hwinfo' && e.enabled));
	const look = (r) =>
		run(async () => {
			await setNextBoot(r.mac, { id: 'hwinfo', label: scan.name });
			const c = data.clients.find((c) => c.mac === r.mac);
			if (c?.screen) await api.post(`/v1/machines/${r.mac}/now`);
			else if (c && sleeps(c)) await api.post(`/v1/machines/${r.mac}/wake`);
		}, `${r.title}: Hardware scan is the next boot`);
</script>

{#snippet problem(id)}{#if errors[id]}<Field.Error>{errors[id]}</Field.Error>{/if}{/snippet}

<Dialog.Root bind:open={() => open, (on) => busy || (open = on)}>
	<Dialog.Content class="max-h-[calc(100dvh-1rem)] overflow-y-auto sm:max-w-2xl" interactOutsideBehavior="ignore">
		<Dialog.Header>
			<Dialog.Title>{review ? `Erase ${rows.length === 1 ? 'this disk' : `these ${rows.length} disks`}?` : `Install ${titles.length === 1 ? titles[0] : `${titles.length} machines`}`}</Dialog.Title>
			<Dialog.Description>
				{review ? `${system.label} installs itself at the next boot within ${hours === 1 ? 'an hour' : `${hours} hours`}. Nobody is asked again.` : 'Nobody has to answer at the machine.'}
			</Dialog.Description>
		</Dialog.Header>
		{#if form && !offer.systems.length}
			<p>There is no system to install yet. Add one on the page <a href="/install" class="underline underline-offset-4">Quick install</a>.</p>
		{:else if form && review}
			<div bind:this={element} class="grid gap-4">
				<ul class="divide-y">
					{#each rows as r (r.mac)}
						{@const d = diskOf(r)}
						<li class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-2">
							<div class="min-w-0">
								<p class="font-medium break-words">{r.title}</p>
								<p class="text-muted-foreground text-xs">{r.mac}{#if !own}{' '}· becomes {r.hostname}{/if}</p>
							</div>
							<div class="min-w-0">
								<p class="text-destructive font-medium break-words">{d.text}</p>
								<p class="text-muted-foreground text-xs break-words">{holds(d)} · seen {ago(r.at)}</p>
							</div>
						</li>
					{/each}
				</ul>
				{#if own}<p>Until then, somebody in your network who copies the MAC can get the answer file with its passwords.</p>{/if}
				{#if !own && (windows || !offer.defaults.saved)}<p>Each machine gets a random password. Its page shows it for 24 hours.</p>{/if}
				<Field.Field orientation="horizontal">
					<Checkbox id="zt-start" bind:checked={start} />
					<Field.Label for="zt-start">Start now: wake up what is off, go on in the boot menu</Field.Label>
				</Field.Field>
				<Dialog.Footer>
					<Button data-keep variant="outline" class="max-sm:h-12" disabled={busy} onclick={() => (review = false)}>Back</Button>
					<Button variant="destructive" class="max-sm:h-12" disabled={!armed} loading={busy} onclick={confirm}>Erase and install</Button>
				</Dialog.Footer>
			</div>
		{:else if form}
			<form novalidate bind:this={element} onsubmit={check} class="grid min-w-0 gap-4">
				<Field.Group class="gap-4">
					<Field.Field>
						<Field.Label for="zt-system">System</Field.Label>
						<Select.Root type="single" bind:value={form.system} onValueChange={() => (errors = {})}>
							<Select.Trigger id="zt-system" class="phone:h-11! w-full">{system?.label ?? 'Pick one'}</Select.Trigger>
							<Select.Content class="max-w-(--bits-select-anchor-width)">
								{#each offer.systems as s (`${s.next} ${s.image}`)}
									<Select.Item value={`${s.next} ${s.image}`} label={s.label} disabled={!!s.bad} class={wraps}>{s.label}{s.bad ? `: ${s.bad}` : ''}</Select.Item>
								{/each}
							</Select.Content>
						</Select.Root>
						{#each shared as [field, text] (field)}<Field.Error>{text}</Field.Error>{/each}
					</Field.Field>
					{#if !own}
						<div class="grid gap-4 sm:grid-cols-3">
							{#if !windows?.server}
								<Field.Field data-invalid={!!errors.user}>
									<Field.Label for="zt-user">User</Field.Label>
									{#if windows}<Input id="zt-user" class="phone:h-11" bind:value={form.winUser} placeholder="user" aria-invalid={!!errors.user} {...plain} />
									{:else}<Input id="zt-user" class="phone:h-11" bind:value={form.user} placeholder={system?.image.split('-')[0]} aria-invalid={!!errors.user} {...plain} />{/if}
									{@render problem('user')}
								</Field.Field>
							{/if}
							<Field.Field data-invalid={!!errors.timezone}>
								<Field.Label>Time zone</Field.Label>
								<SearchSelect items={offer.zones.map((z) => ({ value: z, label: z }))} value={timezone} onpick={(z) => (form.timezone = z)} placeholder="Pick one" aria-label="Time zone" class="phone:h-11" />
								{@render problem('timezone')}
							</Field.Field>
							<Field.Field data-invalid={!!errors.keymap}>
								<Field.Label>Keyboard</Field.Label>
								<SearchSelect items={keymaps} value={keymap} onpick={(k) => (form.keymap = k)} aria-label="Keyboard" class="phone:h-11" />
								{@render problem('keymap')}
							</Field.Field>
						</div>
						{#if scripts.length}
							<Field.Set class="gap-2">
								<Field.Legend variant="label">Post-install scripts</Field.Legend>
								{#each scripts as s (s.id)}
									<Field.Field orientation="horizontal">
										<Checkbox id="zt-{s.id}" bind:checked={() => form.scripts[s.id] ?? s.always, (on) => (form.scripts[s.id] = on)} />
										<Field.Label for="zt-{s.id}" class="font-normal">{s.name}</Field.Label>
									</Field.Field>
								{/each}
							</Field.Set>
						{/if}
					{/if}
					{#if rows.length > 1 && !own}
						<Field.Field>
							<Field.Label for="zt-names">Names</Field.Label>
							<Input id="zt-names" class="phone:h-11 sm:max-w-72" bind:value={() => pattern, rename} placeholder={'pc-{n}'} {...plain} />
						</Field.Field>
					{/if}
				</Field.Group>
				<ul class="divide-y border-y">
					{#each rows as r (r.mac)}
						{@const bad = errors[`machine ${r.mac}`]}
						<li class="grid gap-x-4 gap-y-2 py-3 sm:grid-cols-[1fr_1.6fr]">
							<div class="min-w-0">
								<p class="font-medium break-words">{r.title}</p>
								<p class="text-muted-foreground text-xs">{r.mac}</p>
								{#if bad}<Field.Error>{bad}</Field.Error>{/if}
								{#if rows.length > 1}<Button variant="link" size="sm" class="phone:h-11 px-0 underline" onclick={() => drop(r)}>Leave out</Button>{/if}
							</div>
							<div class="grid min-w-0 gap-2">
								{#if !own}
									<Field.Field data-invalid={!!errors[`hostname ${r.mac}`]}>
										<Field.Label for="zt-name-{r.mac}" class="text-xs">New name</Field.Label>
										<Input id="zt-name-{r.mac}" bind:value={r.hostname} oninput={() => delete errors[`hostname ${r.mac}`]} class="phone:h-11" aria-invalid={!!errors[`hostname ${r.mac}`]} {...plain} />
										{@render problem(`hostname ${r.mac}`)}
										{#if taken.has(plainName(r.hostname))}<Field.Description>Another machine has this name.</Field.Description>{/if}
									</Field.Field>
								{/if}
								{#if r.disks.length}
									<Field.Field data-invalid={!!errors[`disk ${r.mac}`]}>
										<Field.Label for="zt-disk-{r.mac}" class="text-xs">Disk to erase</Field.Label>
										<Select.Root type="single" bind:value={r.disk} onValueChange={() => delete errors[`disk ${r.mac}`]}>
											<Select.Trigger id="zt-disk-{r.mac}" class="phone:h-11! w-full min-w-0" aria-invalid={!!errors[`disk ${r.mac}`]}>
												<span class="truncate">{diskOf(r)?.text ?? (r.disks.length === 1 ? 'Pick a disk' : `Pick one of ${r.disks.length} disks`)}</span>
											</Select.Trigger>
											<Select.Content class="max-w-(--bits-select-anchor-width)">
												{#each r.disks as d, i (i)}
													<Select.Item value={d.key} label={d.text} disabled={!!d.bad} class={wraps}>
														<span class="grid min-w-0"><span>{d.text}</span><span class="text-muted-foreground text-xs">{d.bad || holds(d)}</span></span>
													</Select.Item>
												{/each}
											</Select.Content>
										</Select.Root>
										{@render problem(`disk ${r.mac}`)}
									</Field.Field>
								{:else}
									<p class={errors[`disk ${r.mac}`] ? 'text-destructive' : 'text-muted-foreground'}>
										Its disks are not known yet.
										{#if scan}<Button variant="link" class="phone:h-11 h-auto border-0 px-0 underline" onclick={() => look(r)}>Start the Hardware scan</Button>
										{:else}Add <a href="/images/hardware" class="underline underline-offset-4">Hardware scan</a> and start it there once.{/if}
									</p>
								{/if}
							</div>
						</li>
					{/each}
				</ul>
				<Dialog.Footer>
					<Button type="submit" class="max-sm:h-12" disabled={!rows.length || !system} loading={busy}>Next</Button>
				</Dialog.Footer>
			</form>
		{/if}
	</Dialog.Content>
</Dialog.Root>
