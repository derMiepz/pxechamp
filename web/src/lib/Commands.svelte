<script>
	// The command menu, Ctrl+K: to a page, a machine, an image or a setting, and what one does often. Nothing in here
	// erases anything or restarts a machine. Pages and machines are there at once, the rest comes with the search.
	import { tick } from 'svelte';
	import { setMode, setTheme, theme } from 'mode-watcher';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.js';
	import { clientName, connected, matches, sortClients } from '#lib/format.js';
	import { allThemes } from '#lib/prefs.svelte.js';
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
	let search = $state(''), step = $state(null); // step: a second list, { title, items }
	let went = false; // to another page, which gets the keyboard

	const pages = { Machines: '/', Images: '/images', 'Quick install': '/install', Windows: '/images/windows', Settings: '/settings', Docs: '/docs', API: '/docs?tab=api', Tokens: '/docs?tab=tokens' };
	// each with its id there, TestCommands compares both
	const settings = { 'Date & time': 'region', 'Update time': 'update-time', 'Menu timeout': 'menu-timeout', Interface: 'interface', 'Automatic scan': 'automatic-scan', 'Scan interval': 'scan-every',
		'Address of the web UI': 'web-address', 'Screen of Linux and Windows Setup': 'linux-screen', 'Secure Boot': 'secure-boot', 'Secure Boot key': 'secure-boot-key', 'Windows share port': 'windows-port',
		'Keep logs for': 'keep-logs', 'Server log': 'server-log', 'Splash pictures': 'add-picture', Password: 'current', 'Look for new versions of PXEChamp': 'look-for-releases' };

	async function go(href, id) {
		went = true;
		await goto(href);
		if (!id) return;
		// the page draws its settings when it has them
		for (let i = 0; i < 20 && !document.getElementById(id); i++) await new Promise((r) => setTimeout(r, 50));
		document.getElementById(id)?.scrollIntoView({ block: 'center' });
		document.getElementById(id)?.focus({ preventScroll: true });
	}
	const nextBoots = (c) => ({
		title: `Next boot of ${clientName(c)}`,
		items: () => choices(c).map((t) => ({ id: t.value, label: t.variant ? `${t.label} · ${t.variant}` : t.label, more: t.category, tags: t.tags, on: t.value === chosen(c), run: () => setNext(c, t.value) }))
	});
	const themeStep = {
		title: 'Theme',
		items: () => allThemes(data.themes).map((t) => ({ id: t.value, label: t.label, theme: t, on: t.value === (theme.current || 'default'), run: () => setTheme(t.value === 'default' ? '' : t.value) }))
	};

	// by name: the list must not move while somebody picks
	const machines = $derived(sortClients(data.clients, 'name'));
	// label, more: on the right, also for the search. run: what it does, then: the list that it opens. id: where two can have one label
	const groups = $derived.by(() => {
		if (step) return [{ heading: step.title, items: step.items() }];
		const all = [
			{ heading: 'Pages', items: Object.entries(pages).map(([label, href]) => ({ label, Icon: ArrowRightIcon, run: () => go(href) })) },
			{ heading: 'Machines', items: machines.map((c) => ({ id: c.mac, label: clientName(c), more: c.ip, tags: [c.mac, c.hostname, c.model], Icon: MonitorIcon, run: () => go(`/clients/${c.mac}`) })) }
		];
		if (!search.trim()) return all;
		return [
			...all,
			{
				heading: 'Actions',
				items: [
					...machines.map((c) => ({ id: `next ${c.mac}`, label: `Next boot of ${clientName(c)}`, more: c.next?.label, tags: [c.mac, c.ip], Icon: ArrowRightIcon, then: nextBoots(c) })),
					...machines.filter((c) => !connected(c)).map((c) => ({ id: `wake ${c.mac}`, label: `Wake up ${clientName(c)}`, tags: [c.mac, c.ip], Icon: PowerIcon, run: () => run(() => api.post(`/v1/machines/${c.mac}/wake`), `Waking up ${clientName(c)}`) }))
				]
			},
			{ heading: 'Images', items: data.entries.filter((e) => e.enabled).map((e) => ({ id: e.id, label: e.name, more: e.version, tags: [e.category, ...(e.tags ?? [])], entry: e, run: () => go(`/images/${e.id}`) })) },
			{
				heading: 'Settings',
				items: [
					{ label: 'Theme', Icon: PaletteIcon, then: themeStep },
					...['System', 'Light', 'Dark'].map((m) => ({ label: `Mode: ${m}`, Icon: PaletteIcon, run: () => setMode(m.toLowerCase()) })),
					...Object.entries(settings).map(([label, id]) => ({ label, Icon: SettingsIcon, run: () => go('/settings', id) }))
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
		tick().then(() => {
			if (list) list.scrollTop = 0;
			at = found.length ? key(found[0], found[0].items[0]) : '';
		});
	});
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
