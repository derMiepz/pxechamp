<script>
	// What a client shows in its boot menu or in the Linux it booted, and the keys for it. The server
	// sends the whole screen after each change (console.go, linuxscreen.go).
	import { untrack } from 'svelte';
	import { MediaQuery } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api.js';
	import { LATE, atScreen, formatTime, onDisk } from '#lib/format.js';
	import { data } from '#lib/store.svelte.js';
	import DropFile from '#lib/DropFile.svelte';
	import Paste from '#lib/Paste.svelte';
	import Picture from '#lib/Picture.svelte';
	import StartMenu from '#lib/StartMenu.svelte';
	import TextScreen from '#lib/TextScreen.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import { Progress } from '#lib/components/ui/progress/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { Content as CardContent } from '#lib/components/ui/card/index.js';
	import ArrowDownIcon from '@lucide/svelte/icons/arrow-down';
	import ArrowUpIcon from '@lucide/svelte/icons/arrow-up';
	import ClipboardPasteIcon from '@lucide/svelte/icons/clipboard-paste';
	import KeyboardIcon from '@lucide/svelte/icons/keyboard';
	import UploadIcon from '@lucide/svelte/icons/upload';

	// there: there is, or was, something to show since the page was opened. large: the box is (MachineCard.svelte).
	// shell: the Linux that is connected, for the console
	// restarts: Quick install is through, so the machine goes away
	let { c, onpress, there = $bindable(false), shell = $bindable(null), restarts = false, large = false } = $props();
	const mac = $derived(c.mac);
	let screen = $state.raw(null), socket = $state.raw(null), picture = $state(), waiting = [];
	const advanced = $derived(data.entries.some((e) => e.enabled && e.advanced)); // the menu has the key t

	// "" tells PXEChamp that a message is on the page: it sends the next one then
	const shown = (s) => s.readyState === WebSocket.OPEN && s.send('');
	const show = (s, tiles) => picture.show(tiles).then(() => shown(s), () => s.close());

	let tries = $state(0);
	$effect(() => {
		tries;
		const s = new WebSocket(`${location.origin.replace('http', 'ws')}/api/clients/${mac}/screen`);
		s.binaryType = 'arraybuffer';
		waiting = [];
		s.onmessage = (ev) => {
			if (typeof ev.data !== 'string') {
				const tiles = new Uint8Array(ev.data);
				if (picture) show(s, tiles);
				else if (screen?.linux?.graphics) waiting.push(tiles); // the first ones come before there is a place for them
				else shown(s); // the last one of a picture that is gone
				return;
			}
			const now = JSON.parse(ev.data);
			if (now) {
				if (lost || !!now.linux !== !!screen?.linux) (of = c.last?.at), (loads = false); // what it had started last when this screen came
				(screen = now), (lost = 0);
				if (!now.linux?.graphics) waiting.splice(0).forEach(() => shown(s)); // else the server waits for them for ever
			}
			else lost ||= Date.now();
			shown(s);
		};
		let timer;
		s.onclose = () => (timer = setTimeout(() => tries++, 1000));
		socket = s;
		return () => {
			s.onclose = null;
			clearTimeout(timer);
			s.close();
		};
	});

	$effect(() => {
		if (picture) waiting.splice(0).forEach((tiles) => show(socket, tiles));
	});

	// While there is no connection the last screen stays, dimmed, with a sentence: a Linux that sets up its network
	// is gone for a while (c.awaits), or the machine is off or runs something that shows no screen.
	let of = $state(), loads = $state(false), lost = $state(1), late = $state(false);
	const away = $derived(lost > 0);
	const gone = $derived(c.awaits?.windows && c.awaits.seen); // for good, when away: its restart ends it
	$effect(() => {
		if (screen || c.awaits || broken) there = true;
	});
	const broken = $derived(!!c.last && c.last.label === data.entries.find((e) => e.id === 'start-system')?.name); // its GRUB runs, or the system from the disk
	// its disk is picked at the machine alone: the screen of Linux is off in the settings
	const alone = $derived(atScreen(c) && !data.settings?.linux_screen && ['starting', 'waiting', 'keyboard'].includes(c.install?.state));
	const starting = $derived(alone || c.install?.state === 'starting'); // Quick install, also on a machine that shows no screen
	const startsUp = $derived(alone ? 'Pick the disk at the machine. Its screen is not shown here: that is off in the settings.' : `${c.last?.label ?? 'Quick install'} is starting. ${starting ? 'Its questions show' : 'Its screen shows'} here once it has a network.`);
	const disk = $derived(data.entries.find((e) => e.id === 'local')?.name);
	// iPXE ends with "Could not boot" then, which reads like a fault
	const toDisk = $derived(away && !c.awaits && c.last?.label === disk && c.last.at !== of);
	const other = $derived(c.last && (c.last.at !== of || loads));
	$effect(() => {
		if (!away && !linux && c.last?.result === 'loading') loads = true; // the page was opened in the middle of it
	});
	// no word at all after this time: there is most likely no driver for the network card
	const patience = $derived(c.awaits?.soon && !c.awaits.seen ? 2 * 60_000 : LATE);
	const driver = $derived(c.awaits?.windows ? '' : ` Maybe the system has no driver for the network card.${/^Debian (Bookworm|Trixie)/.test(c.last?.label) ? ' Debian Forky has newer drivers.' : ''}`);
	// a number: c is a new object after each reload, and the words and the box must not jump then
	const until = $derived(away && c.awaits && c.last?.result !== 'loading' ? Math.max(lost, new Date(c.awaits.since).getTime()) + patience : 0);
	$effect(() => {
		late = !!until && Date.now() >= until;
		if (!until || late) return;
		const timer = setTimeout(() => (late = true), until - Date.now());
		return () => clearTimeout(timer);
	});

	// its image is loaded, its first screen is not here yet (other: also when the server has it already)
	const boots = $derived(!late && c.last?.result === 'loaded' && c.awaits && !c.awaits.restart && (!c.awaits.seen || (other && (c.awaits.here || c.awaits.setup))));

	// "Start a broken system" has all of the box, from its start until something else begins
	const covered = $derived(broken && away && !(late && c.awaits?.restart));
	const asks = $derived(covered && !c.awaits?.restart && c.found?.state === 'menu');
	let picked = $state(''), choice = $state(); // picked: see StartMenu.svelte
	$effect(() => {
		if (c.found?.state !== 'menu' || (picked === 'cancel' && !c.found.seconds)) picked = '';
	});
	// the keyboard goes to the menu when it was at the screen, or nowhere
	$effect(() => {
		if (asks && choice && untrack(() => large || document.activeElement === document.body || view.contains(document.activeElement))) focus();
	});
	async function pick(what, job) {
		onpress();
		picked = what;
		try {
			await job();
		} catch (e) {
			picked = '';
			if (e.status !== 401) toast.error(e.message);
		}
	}
	const start = (system) => pick(system, () => api.post(`/clients/${mac}/start`, { system }));
	const cancel = () => pick('cancel', () => api.post(`/clients/${mac}/start`, { system: '' }));
	// its GRUB may not see a disk that was plugged in later, so it starts once more
	const again = () => pick('again', async () => {
		await api.put(`/v1/machines/${mac}`, { next: 'start-system' });
		await api.post(`/v1/machines/${mac}/restart`);
	});

	// the picture as large as its box, whatever shape the two have
	const side = new MediaQuery('(pointer: coarse) and (orientation: landscape) and (height < 30rem)'); // as in layout.css
	const LARGE = '[container-type:size] [&_canvas]:w-[min(100cqw,100cqh*var(--shape))]';
	const UP = '\x1b[A', DOWN = '\x1b[B', ENTER = '\r', ESC = '\x1b';
	const linux = $derived(screen?.linux);
	$effect(() => {
		shell = !away && linux && !linux.windows ? linux : null;
	});
	const windows = $derived(linux ? linux.windows : c.awaits?.windows); // Windows Setup: only a picture

	const files = $derived(!!linux?.files && !away && !['started', 'loading', 'writing'].includes(c.install?.state));

	let copier = $state(), chooser = $state(null); // for Upload files
	let paste = $state(), pasting = $state(false);
	// not into the boot menu: there each letter is a key
	function pasted(ev) {
		ev.preventDefault();
		ev.stopPropagation(); // xterm.js would type it, too
		paste?.ask(ev.clipboardData.getData('text/plain'));
	}

	// one after the other, so that they arrive in order
	let last = Promise.resolve();
	const tapped = { [UP]: [103], [DOWN]: [108], [ENTER]: [28], [ESC]: [1], '\t': [15], '\x03': [29, 46] }; // for a graphical screen
	// what a browser keeps for itself, and a phone does not have. Windows takes Ctrl+Alt+Del only from a real keyboard
	let more = $state(false);
	const kept = $derived([
		...(windows ? [['Shift+F10', 42, 68]] : [['Ctrl+Alt+Del', 29, 56, 111]]),
		['Alt+Tab', 56, 15], ['Alt+F4', 56, 62], ['Windows key', 125],
		...(windows ? [] : [1, 2, 3, 4, 5, 6].map((n) => [`Ctrl+Alt+F${n}`, 29, 56, 58 + n]))
	]);
	const named = { [UP]: 'ArrowUp', [DOWN]: 'ArrowDown', [ENTER]: 'Enter', [ESC]: 'Escape' };
	function press(keys, tty) {
		if (asks) return choice.press(named[keys]);
		if (picture && linux?.graphics && tapped[keys]) return onpress(), picture.tap(...tapped[keys]);
		post(keys, tty).catch((e) => e.status !== 401 && toast.error(e.message));
	}
	function post(keys, tty) {
		onpress();
		return (last = last.catch(() => {}).then(() => api.post(`/clients/${mac}/keys`, { keys, tty })));
	}

	// iPXE takes 32 bytes at once
	function typed(text) {
		for (const c = [...text]; c.length; ) press(c.splice(0, 8).join(''));
	}

	const row = $derived(large ? 'max-sm:col-span-4' : 'max-sm:col-span-2'); // a key as wide as all: large, a phone has four beside each other
	const pair = $derived(large && !files ? 'max-sm:col-span-2' : ''); // with Upload files the three share a row
	let view = $state(null);
	// somebody uses the keyboard of the machine
	export const holds = () => !(asks && !c.found.seconds) && !!view?.firstElementChild.contains(document.activeElement);

	// The box has the shape of a monitor until it knows better. On a phone it has the height of what it shows, never shrinks, and 48 rows of a
	// Linux console fit
	let width = $state(0), height = $state(0), tall = $state(0), wide = $state(0); // wide: the width before it was hidden
	const starts = $derived(!!linux || !!c.awaits);
	const phone = $derived((width || wide) < 600 || side.current);
	const behind = $derived(phone ? null : screen?.picture); // not on a phone
	const floor = $derived(!phone ? (width || wide) * 0.75 : starts && !side.current ? 512 : 0);
	const small = $derived(linux?.graphics && (width || wide) < 600); // a picture on a phone: its keys stay near
	// With a picture or the text of a Linux the box has its shape, without black above and below. It follows what has stayed
	// for a second, so a login manager, a text in between or a lost connection does not make the page jump
	let shape = $state(0), letters = $state(0), fit = $state(0); // of the picture, the text and the box, 0: that of a monitor
	const drawn = $derived(!linux || linux.problem ? 0 : linux.graphics ? shape : letters);
	$effect(() => {
		if (away || !width || phone || large || drawn === fit) return;
		const timer = setTimeout(() => (fit = drawn), 1000);
		return () => clearTimeout(timer);
	});
	const fitted = $derived(fit && !phone ? (width || wide) / fit : 0);
	const held = $derived(!large && fitted && drawn !== fit); // what is new gets its room when it stays
	$effect(() => {
		const now = height; // read each time, else the effect does not wait for it
		if (!width || large || small) return; // hidden, or large
		if (width !== untrack(() => wide)) (wide = width), (tall = 0);
		else if (phone && now > untrack(() => tall)) tall = now;
	});
	// the keyboard goes to the machine at once; on a phone it would cover the screen
	$effect(() => {
		linux?.graphics;
		if (large) focus();
	});
	export function focus() {
		if (asks && choice && view?.offsetParent) return choice.focus();
		if (away || !view?.offsetParent) return false;
		(matchMedia('(pointer: coarse)').matches ? view : (view.querySelector('textarea, canvas:not([hidden])') ?? view)).focus({ preventScroll: large });
	}
</script>

<!-- a page that the browser keeps for "back" would go on looking -->
<svelte:window onpagehide={() => { if (socket) (socket.onclose = null), socket.close(); }} onpageshow={(ev) => ev.persisted && tries++} />

{#snippet key(k, label, extra = '', Icon = null)}
	<Button
		variant="outline"
		size={Icon ? 'icon-sm' : 'sm'}
		aria-label={label}
		class={['side:w-full phone:h-12 phone:text-base touch-manipulation max-sm:w-full', extra]}
		onclick={() => press(k)}>{#if Icon}<Icon class="size-3.5 phone:size-6" />{:else}{label}{/if}</Button>
{/snippet}

<!-- why there is no screen -->
{#snippet words()}
	{#if c.awaits?.restart || c.found?.state === 'reboots'}
		{#if !late}
			The machine reboots{c.next ? ` into ${c.next.label}` : ''}.
		{:else}
			The machine is not back in the boot menu after 5 minutes. {c.awaits.restart === 'network' ? 'Look at it.' : 'It may have started from its disk.'}
		{/if}
	{:else if restarts && c.last?.label !== disk}
		The machine reboots.
	{:else if broken}
		{#if c.found?.state === 'starting'}{c.last.label} is starting.
		{:else if c.found}{onDisk(c.found.systems[0]).name} starts. Its screen can't be shown.
		{:else}Look at its monitor: its menu does not show here.{/if}
	{:else if c.last?.result === 'loading'}
		{c.last.label} is loading.
	{:else if !c.awaits && starting}
		{startsUp}
	{:else if !c.awaits}
		{!other ? 'No connection to the machine.' : toDisk ? 'The machine starts from its disk.' : `${c.last.label} was started, its screen can't be shown.`}
	{:else if gone}
		Windows Setup is not connected any more. After its restart, Windows can't be shown here.
	{:else if !c.awaits?.seen}
		{late ? `No word from ${c.last?.label} for ${patience / 60_000} minutes. Look at the machine.${driver}` : startsUp}
	{:else}
		{late
			? `No word from ${c.last?.label} since ${formatTime(new Date(c.awaits.since))}. Look at the machine.`
			: `No connection to ${c.last?.label} at the moment.`}
	{/if}
{/snippet}

{#if there}
		<CardContent class={large ? 'h-full px-0' : 'grid gap-3'}>
			<!-- on a phone there is nothing to click for: the buttons below are the keys -->
			<p class={['text-muted-foreground -mt-2 max-sm:hidden', large && 'hidden', away && 'invisible']}>Click it to use your keyboard{linux?.graphics ? ' and mouse' : ''}{linux ? ', Shift+Tab leaves it' : ''}.</p>
			<!-- with a phone held sideways the keys are beside the screen -->
			<div bind:this={view} tabindex="-1" onpastecapture={pasted} class={['side:grid-cols-[minmax(0,1fr)_8rem] grid gap-3 outline-none', large ? 'side:grid-rows-1 h-full grid-rows-[minmax(0,1fr)_auto]' : 'side:-mx-3']}>
			<div bind:clientWidth={width} bind:clientHeight={height} style:min-height={large || small ? null : `${fitted || Math.max(floor, tall)}px`} style:max-height={held ? `${fitted}px` : null} class={['relative min-w-0 rounded-md bg-black', held && 'overflow-clip', large ? LARGE : 'grid']}>
			<!-- inert: no keys and no mouse while nobody is there to take them -->
			<div inert={away} class={['min-w-0', covered && '[grid-area:1/1]', toDisk || covered ? 'invisible' : away && 'opacity-40', large ? 'grid h-full place-content-center' : ['grid grid-cols-[minmax(0,1fr)]', (linux?.graphics || behind) && 'content-center']]}>
			{#if !screen}
				<div class="aspect-4/3 w-full rounded-md bg-black"></div>
			{:else if linux?.graphics}
				<Picture bind:this={picture} bind:shape {socket} problem={linux.problem} />
			{:else}
			<TextScreen bind:shape={letters} {screen} onkeys={typed} {large} picture={behind} />
			{/if}
			</div>
			<DropFile bind:this={copier} {mac} on={files} />
			<Paste bind:this={paste} bind:busy={pasting} linux={away ? null : linux} boot={c.last?.at} keys={post} input={(events) => picture.type(events)} onclose={focus} />
			{#if covered}
				<div class={['grid rounded-md bg-black', large ? 'absolute inset-0 overflow-y-auto' : 'relative [grid-area:1/1]']}>
					{#if asks}
						<StartMenu bind:this={choice} found={c.found} {picked} onstart={start} oncancel={cancel} onagain={again} />
					{:else}
						<p role="status" class="m-auto flex max-w-md items-center gap-3 p-4 text-[#ccc]">
							{#if c.awaits?.restart || ['starting', 'reboots'].includes(c.found?.state)}<Spinner role="presentation" aria-label={null} class="shrink-0" />{/if}
							<span class="min-w-0">{@render words()}</span>
						</p>
					{/if}
				</div>
			{:else if away}
				<div class="absolute inset-0 grid place-items-center p-4">
					<div role="status" class="bg-background text-foreground flex max-w-md items-center gap-3 rounded-md border px-4 py-3 text-sm shadow-sm">
						{#if boots}
							<div class="grid w-48 gap-2">
								Loaded. {c.awaits.windows ? 'Windows' : 'Linux'} starts
								<Progress value={null} aria-label="Start" class="[&>div]:w-1/3 [&>div]:flex-none [&>div]:animate-[through_1.6s_linear_-0.8s_infinite] motion-reduce:[&>div]:[animation-play-state:paused]" />
							</div>
						{:else}
						{#if !late && (c.awaits || starting) && !gone}<Spinner role="presentation" aria-label={null} class="shrink-0" />{/if}
						<span class="min-w-0">
							{@render words()}
						</span>
						{/if}
					</div>
				</div>
			{/if}
			</div>
			<!-- on a phone they are as big as a thumb -->
			<div class={['side:grid side:grid-cols-2 grid content-start gap-2 sm:flex sm:flex-wrap', files && 'side:gap-1 side:[&_button]:h-11', large ? 'grid-cols-4' : 'grid-cols-2', away && !asks && 'opacity-50']} inert={away && !asks}>
				{#if advanced && !linux && !away}{@render key('t', 'Advanced', ['phone:flex hidden side:col-span-2', row])}{/if}
				{@render key(UP, 'Up', '', ArrowUpIcon)}
				{@render key(DOWN, 'Down', '', ArrowDownIcon)}
				{@render key(ENTER, 'Enter')}
				{@render key(ESC, 'Esc')}
				{#if (starts || away) && !covered}
					{@render key('\t', 'Tab', pair)}
					{#if !windows}
					{@render key('\x03', 'Ctrl+C', pair)}
					<div role="group" aria-label="Text console" class={['side:col-span-2 side:grid side:grid-cols-3 grid grid-cols-6 gap-2 sm:flex', row, large && files && 'max-sm:order-last']}>
						{#each [1, 2, 3, 4, 5, 6] as n (n)}
							<Button variant={n === linux?.tty ? 'secondary' : 'outline'} size="sm" class="phone:h-12 phone:text-base touch-manipulation" aria-label="Console {n}" onclick={() => press('', n)}>{n}</Button>
						{/each}
					</div>
					{/if}
				{/if}
				{#if linux?.graphics && !linux.problem && !away}
					<Popover.Root bind:open={more}>
						<Popover.Trigger>
							{#snippet child({ props })}
								<Button {...props} variant="outline" size="sm" class={['phone:h-12 side:w-full side:text-sm phone:text-base touch-manipulation max-sm:w-full side:col-span-2', row]}><KeyboardIcon class="phone:hidden size-3.5" /> Keys</Button>
							{/snippet}
						</Popover.Trigger>
						<Popover.Content side="top" align="start" collisionPadding={8} class="grid w-72 grid-cols-2 gap-2" onCloseAutoFocus={(ev) => large && (ev.preventDefault(), focus())}>
							{#each kept as [label, ...codes] (label)}
								<Button variant="outline" size="sm" class="phone:h-12 touch-manipulation" onclick={() => (onpress(), picture?.tap(...codes), (more = false))}>{label}</Button>
							{/each}
						</Popover.Content>
					</Popover.Root>
				{/if}
				{#if linux && !away}
					<Button variant="outline" size="sm" class={['phone:h-12 side:w-full side:text-sm phone:text-base touch-manipulation max-sm:w-full', !files && 'max-sm:col-span-2 side:col-span-2']} disabled={pasting || !paste?.can()} onclick={() => (onpress(), paste.ask())}><ClipboardPasteIcon class="phone:hidden size-3.5" /> Paste</Button>
				{/if}
				{#if files}
					<input type="file" multiple hidden bind:this={chooser} onchange={(ev) => (onpress(), copier.add([...ev.target.files]), (ev.target.value = ''), large && focus())} />
					<Button variant="outline" size="sm" aria-label="Upload files" class="side:ml-0 side:w-full side:text-sm phone:h-12 phone:text-base touch-manipulation max-sm:w-full sm:ml-auto" onclick={() => chooser.click()}><UploadIcon class="phone:hidden size-3.5" /> Upload<span class={['side:hidden', large && 'max-sm:hidden']}>files</span></Button>
				{/if}
			</div>
			</div>
		</CardContent>
{:else}
	<CardContent class={large ? 'h-full px-0' : ''}>
		<div class={['grid place-items-center rounded-md bg-black text-[#aaa]', large ? 'h-full' : 'h-24']}>
			{#if starting}
				<p role="status" class="flex items-center gap-3 text-sm"><Spinner role="presentation" aria-label={null} />{startsUp}</p>
			{:else}Screen not shared{/if}
		</div>
	</CardContent>
{/if}
