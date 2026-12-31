<script>
	// The command menu, Ctrl+K: to a page, a card on it, a machine, an image or a setting, and what one does often. Nothing in here
	// erases anything or restarts a machine. Machines and pages are there at once, the rest comes with the search.
	import { tick, untrack } from 'svelte';
	import { setMode, setTheme, theme } from 'mode-watcher';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.js';
	import { clientName, connected, matches, sortClients } from '#lib/format.js';
	import { allThemes, prefs, showTheme } from '#lib/prefs.svelte.js';
	import { data, run } from '#lib/store.svelte.js';
	import { choices, chosen, setNext } from '#lib/NextBoot.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import ThemeSwatch from '#lib/ThemeSwatch.svelte';
	import * as Command from '#lib/components/ui/command/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import ArrowRightIcon from '@lucide/svelte/icons/arrow-right';
	import MonitorIcon from '@lucide/svelte/icons/monitor';
	import PaletteIcon from '@lucide/svelte/icons/palette';
	import PowerIcon from '@lucide/svelte/icons/power';
	import SettingsIcon from '@lucide/svelte/icons/settings';

	let { open = $bindable(false) } = $props();
	let search = $state(''), step = $state.raw(null); // step: a second list, { title, items }
	let went = false; // to another page, which gets the keyboard

	const pages = { Machines: '/', Images: '/images', 'Quick install': '/install', Windows: '/images/windows', Settings: '/settings', Docs: '/docs', API: '/docs?tab=api', Tokens: '/docs?tab=tokens' };
	// with the search: more pages, and the cards of a page by their titles. TestCommands compares all with the pages
	const morePages = { Hardware: '/images/hardware', 'UEFI Shell': '/images/uefi-shell', FreeDOS: '/images/freedos-files' };
	const cards = {
		'Quick install': ['Systems', 'Defaults', 'SSH keys', 'Post-install scripts'],
		Windows: ['Unattended', 'Defaults', 'Windows 11 without TPM 2.0', 'Drivers', 'Your own answer files'],
		Settings: ['Browser', 'Server', 'Logs', 'Splash pictures', 'About'],
		Tokens: ['API tokens']
	};
	// the settings, each with its id there
	const settings = { 'Date & time': 'region', 'Update time': 'update-time', 'Menu timeout': 'menu-timeout', Interface: 'interface', 'Automatic scan': 'automatic-scan', 'Scan interval': 'scan-every',
		'Address of the web UI': 'web-address', 'Screen of Linux and Windows Setup': 'linux-screen', 'Secure Boot': 'secure-boot', 'Secure Boot key': 'secure-boot-key', 'Windows share port': 'windows-port',
		'Keep logs for': 'keep-logs', 'Server log': 'server-log', Password: 'current', 'Look for new versions of PXEChamp': 'look-for-releases' };

	// find: what to go to there. The page draws it when it has its data, and may still grow above it
	async function go(href, find, block) {
		went = true;
		await goto(href);
		for (let i = 0; find && !find() && i < 40; i++) await new Promise((r) => setTimeout(r, 50));
		const el = find?.();
		if (!el) return;
		el.focus({ preventScroll: true });
		el.scrollIntoView({ block });
		const grows = new ResizeObserver(() => el.scrollIntoView({ block }));
		grows.observe(document.querySelector('main'));
		const stop = new AbortController(), own = () => (grows.disconnect(), stop.abort());
		for (const act of ['wheel', 'pointerdown', 'keydown']) addEventListener(act, own, { signal: stop.signal });
		setTimeout(own, 2000);
	}
	const goSetting = (id) => go(pages.Settings, () => document.getElementById(id), 'center');
	const goCard = (page, title) =>
		go(pages[page], () => {
			const el = [...document.querySelectorAll('main :is([data-slot=card-title], h2)')].find((t) => t.textContent.trim() === title);
			if (el) (el.tabIndex = -1), (el.style.cssText = 'outline: none; scroll-margin-top: 5rem'); // Tab goes on from here
			return el;
		}, 'start');
	const nextBoots = (c) => ({
		title: `Next boot of ${clientName(c)}`,
		items: () => choices(c).map((t) => ({ id: t.value, label: t.variant ? `${t.label} · ${t.variant}` : t.label, more: t.category, tags: t.tags, on: t.value === chosen(c), run: () => setNext(c, t.value) }))
	});
	const themeStep = {
		title: 'Theme',
		items: () => allThemes(data.themes).map((t) => ({ id: t.value, label: t.label, theme: t, on: t.value === (theme.current || 'default'), run: () => setTheme(t.value === 'default' ? '' : t.value) }))
	};

	// as in the list of machines, but in the order from when this was opened: nothing moves while somebody picks
	const order = $derived(open ? untrack(() => sortClients(data.clients, prefs.sort).map((c) => c.mac)) : []);
	const place = (c) => (order.indexOf(c.mac) + 1 || Infinity);
	const machines = $derived(data.clients.toSorted((a, b) => (place(a) < place(b) ? -1 : +(place(a) > place(b)))));
	// label, more: on the right, also for the search. run: what it does, then: the list that it opens. id: where two can have one label
	const groups = $derived.by(() => {
		if (step) return [{ heading: step.title, items: step.items() }];
		const all = [
			{ heading: 'Machines', items: machines.map((c) => ({ id: c.mac, label: clientName(c), more: c.ip, tags: [c.mac, c.hostname, c.model], Icon: MonitorIcon, run: () => go(`/clients/${c.mac}`) })) },
			{ heading: 'Pages', items: Object.entries(pages).map(([label, href]) => ({ label, Icon: ArrowRightIcon, run: () => go(href) })) }
		];
		if (!search.trim()) return all.filter((g) => g.items.length);
		all[1].items.push(
			...Object.entries(morePages).map(([label, href]) => ({ label, more: 'Images', Icon: ArrowRightIcon, run: () => go(href) })),
			...Object.entries(cards).flatMap(([page, titles]) => titles.map((label) => ({ id: `${page} ${label}`, label, more: page, Icon: ArrowRightIcon, run: () => goCard(page, label) })))
		);
		return [
			...all,
			{
				heading: 'Actions',
				items: [
					...machines.map((c) => ({ id: `next ${c.mac}`, label: `Next boot of ${clientName(c)}`, more: c.next?.label, tags: [c.mac, c.ip], Icon: ArrowRightIcon, then: nextBoots(c) })),
					...machines.filter((c) => !connected(c)).map((c) => ({ id: `wake ${c.mac}`, label: `Wake up ${clientName(c)}`, tags: [c.mac, c.ip], Icon: PowerIcon, run: () => run(() => api.post(`/v1/machines/${c.mac}/wake`), `Waking up ${clientName(c)}`) }))
				]
			},
			{ heading: 'Images', items: data.entries.filter((e) => e.enabled && !Object.values(morePages).includes(`/images/${e.id}`)).map((e) => ({ id: e.id, label: e.name, more: e.version, tags: [e.category, ...(e.tags ?? [])], entry: e, run: () => go(`/images/${e.id}`) })) },
			{
				heading: 'Settings',
				items: [
					{ label: 'Theme', Icon: PaletteIcon, then: themeStep },
					...['System', 'Light', 'Dark'].map((m) => ({ label: `Mode: ${m}`, Icon: PaletteIcon, run: () => setMode(m.toLowerCase()) })),
					...Object.entries(settings).map(([label, id]) => ({ label, more: 'Settings', Icon: SettingsIcon, run: () => goSetting(id) }))
				]
			}
		];
	});
	const found = $derived(groups.map((g) => ({ ...g, items: g.items.filter((i) => matches(search, i.label, i.more, i.tags)) })).filter((g) => g.items.length));

	function pick(item) {
		search = '';
		if (item.then) return (step = item.then);
		open = false;
		item.run();
	}
	function back(ev) {
		if (!step || search || ev.key !== 'Backspace') return;
		ev.preventDefault();
		step = null;
	}
	const key = (g, i) => `${g.heading} ${i.id ?? i.label}`;
	let list = $state(null), at = $state('');
	$effect(() => {
		search, step;
		tick().then(async () => {
			if (list) list.scrollTop = 0;
			// a second list begins at what is chosen now
			at = found.length ? key(found[0], (!search && found[0].items.find((i) => i.on)) || found[0].items[0]) : '';
			await tick();
			list?.querySelector('[data-selected]')?.scrollIntoView({ block: 'nearest' });
		});
	});
	// the themes show while one goes through them, as in the settings
	const themes = $derived(open && step === themeStep);
	$effect(() => {
		if (themes) showTheme(found[0]?.items.find((i) => key(found[0], i) === at)?.id);
	});
	$effect(() => themes && (() => showTheme()));
	// ready for the next time
	$effect(() => {
		if (open) (search = ''), (step = null), (went = false);
	});
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		showCloseButton={false}
		class="top-4 translate-y-0 overflow-hidden rounded-xl! p-0 sm:top-[15vh] sm:max-w-lg"
		onCloseAutoFocus={(ev) => went && ev.preventDefault()}
		onEscapeKeydown={(ev) => step && (ev.preventDefault(), (step = null), (search = ''))}
	>
		<Dialog.Title class="sr-only">Commands</Dialog.Title>
		<!-- its vim keys have Ctrl+K, too -->
		<Command.Root bind:value={at} shouldFilter={false} vimBindings={false} label="Commands">
			<Command.Input bind:value={search} onkeydown={back} placeholder={step ? step.title : 'Page, machine, image or setting'} />
			<Command.List bind:ref={list} class="max-h-[50dvh]">
				{#if !found.length}<p class="py-6 text-center text-sm" role="status">Nothing found.</p>{/if}
				{#each found as g (g.heading)}
					<Command.Group heading={g.heading}>
						{#each g.items as i (key(g, i))}
							<Command.Item value={key(g, i)} data-checked={!!i.on} class="phone:min-h-11" onSelect={() => pick(i)}>
								{#if i.theme}<ThemeSwatch theme={i.theme} />{:else if i.entry}<EntryIcon e={i.entry} />{:else if i.Icon}<i.Icon />{/if}
								<span class="flex-1 truncate">{i.label}{i.then ? ' …' : ''}</span>
								{#if i.more}<span class="text-muted-foreground shrink-0 text-xs">{i.more}</span>{/if}
							</Command.Item>
						{/each}
					</Command.Group>
				{/each}
			</Command.List>
		</Command.Root>
	</Dialog.Content>
</Dialog.Root>
