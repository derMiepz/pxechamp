<script>
	// What a machine does now, in one box that is always there: its screen, a console and Quick install or Windows Unattended, a tab each. When there is
	// something to do or to read in Quick install its tab lights up. The page itself only goes from there to the screen. The tab is in the address:
	// ?tab=install, ?tab=console, nothing for the screen. All of it can fill the window.
	import { tick, untrack } from 'svelte';
	import { MediaQuery } from 'svelte/reactivity';
	import { afterNavigate, replaceState } from '$app/navigation';
	import { page } from '$app/state';
	import { atScreen, clientName, noQuick } from '#lib/format.js';
	import { freeSpace } from '#lib/freespace.svelte.js';
	import BootBar from '#lib/BootBar.svelte';
	import Console from '#lib/Console.svelte';
	import QuickInstall from '#lib/QuickInstall.svelte';
	import Screen from '#lib/Screen.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import MaximizeIcon from '@lucide/svelte/icons/maximize-2';

	// details: GET /v1/machines/MAC. onscripts: shows the output of the post-install scripts, below the box. follow(): whether somebody has just started something from this page
	let { c, details, onscripts, follow, onpress } = $props();
	let step = $state(''), name = $state(''), there = $state(false);
	let card = $state(null), screen = $state(), terminal = $state(), button = $state(null);
	const asked = untrack(() => page.url.searchParams.get('tab'));
	let tab = $state(untrack(() => ((asked === 'install' && c.install && !noQuick(c)) || (asked === 'console' && c.awaits?.here) ? asked : 'screen')));
	let shell = $state(null), opened = $state(untrack(() => tab === 'console')); // the first look at the console opens it
	$effect(() => {
		const url = new URL(location.href);
		if (tab === 'screen') url.searchParams.delete('tab');
		else url.searchParams.set('tab', tab);
		if (url.href !== location.href) replaceState(url, page.state);
	});
	const seen = $derived(!!c.screen || !!c.awaits); // it shows its screen, or will

	const ready = $derived(!!step && step !== 'starting'); // Quick install has something to show

	// the tab of a step, none: as it is
	const read = ['overview', 'done', 'failed', 'conflict', 'end'];
	let first = true; // until the first step
	function wanted() {
		if (read.includes(step)) return 'install';
		if (tab === 'console') return ''; // only for what one has to read
		if (!step) return tab === 'install' && first && c.install ? '' : 'screen'; // it is about to say its step
		if (step === 'starting') return 'screen'; // there is nothing to do yet
		if (step === 'run') return !seen ? 'install' : tab === 'install' && first ? '' : 'screen'; // a reload keeps the tab
		return !there || (step === 'late' && !c.screen && !c.awaits?.here) ? 'install' : '';
	}
	let typed = 0; // when somebody typed last, or used the screen
	const used = () => (typed = Date.now());
	const busy = () => Date.now() - typed < 5000 || [...document.querySelectorAll('[role=dialog], [role=alertdialog]')].some((d) => d !== popup?.parentElement);
	let wish = $state(false), timer; // wish: Quick install lights up

	// Large: the box moves into a popup without edges as it is, with the connection, the picture and what was typed
	let large = $state(false), home = $state(null), popup = $state(null), box = $state(null);
	const free = freeSpace(() => large);
	const room = $derived(large && !!popup);
	const side = new MediaQuery('(pointer: coarse) and (orientation: landscape) and (height < 30rem)'); // as in layout.css
	const flat = $derived(room && side.current); // a phone held sideways has no height to give away
	function enlarge() {
		home.style.minHeight = `${home.offsetHeight}px`; // the page behind it keeps its height
		large = true;
	}
	$effect(() => {
		if (!box || !home) return;
		(room ? popup : home).append(box);
		if (room && untrack(() => tab) === 'console') terminal.focus();
		if (!large) home.style.minHeight = ''; // not room: there is none yet while the popup opens
		document.documentElement.style.scrollbarGutter = room ? 'auto' : ''; // the page behind it is not seen
	});
	const none = $derived(!step && !c.install);
	$effect(() => {
		step, none;
		untrack(() => {
			const to = wanted();
			wish = to === 'install' && tab !== 'install';
			if (to === 'screen') toScreen();
			else if (tab === 'install' && step) look(first ? asked === 'install' : read.includes(step) || follow());
			if (step) first = false;
		});
		return () => clearTimeout(timer);
	});
	async function toScreen() {
		if (busy() && tab === 'install' && ready) return (timer = setTimeout(toScreen, 1000));
		const inside = tab === 'install' && card.contains(document.activeElement);
		const before = card.getBoundingClientRect();
		const watched = before.height && before.top < innerHeight && before.bottom > 0;
		tab = 'screen';
		await tick();
		if (inside && step) card.querySelector('[role=tab][data-state=active]')?.focus({ preventScroll: true });
		if (step) look(watched || follow());
	}
	// all of it in sight, for who looks at it, waits for it or came for it
	async function look(wants) {
		await tick();
		if (!wants || large || !card || c.install?.stops) return; // Cancel is on top of the page
		const { top, bottom } = card.getBoundingClientRect();
		if (top < 0 || bottom > innerHeight) card.scrollIntoView({ behavior: 'smooth' });
	}
	async function scripts() {
		if (large) {
			large = false;
			await new Promise((done) => setTimeout(done, 100)); // the page behind it can scroll again
		}
		onscripts();
	}
	// in the large box the keyboard is at the machine again after a look at the bar
	function back() {
		if (!room || tab === 'install') return false;
		return (tab === 'console' ? terminal : screen)?.focus() !== false;
	}
	// from Ctrl+K, also when this is the page already
	afterNavigate(({ to, type }) => type === 'goto' && to.url.searchParams.get('tab') === 'console' && c.awaits?.here && choose('console'));
	function choose(value) {
		clearTimeout(timer);
		tab = value;
		if (value === 'install') wish = false;
		if (value !== 'console') return;
		opened = true;
		tick().then(() => terminal?.focus());
	}
</script>

<svelte:window
	onkeydowncapture={(ev) => ev.target.matches?.('input, textarea, canvas, [contenteditable]') && used()}
	onpointermovecapture={() => (screen?.holds() || terminal?.holds()) && used()}
/>

{#snippet trigger(value, label, disabled)}
	<Tabs.Trigger {value} {disabled} class="px-3 max-sm:px-1.5">
		{label}
		{#if wish && value === 'install'}<span class="bg-primary absolute top-0.5 right-0.5 size-2 animate-pulse rounded-full"><span class="sr-only">new</span></span>{/if}
	</Tabs.Trigger>
{/snippet}

<!-- before the box: what the box opens, a list or a question, lies above it then -->
<Dialog.Root bind:open={large}>
	<!-- Esc belongs to the machine while the screen has the keyboard -->
	<Dialog.Content
		onEscapeKeydown={(ev) => (screen?.holds() || terminal?.holds()) && ev.preventDefault()}
		interactOutsideBehavior="ignore"
		onOpenAutoFocus={(ev) => {
			if (tab === 'install') return;
			ev.preventDefault(); // the screen and the console take it themselves. Else nobody, not the choice of the next boot
			tick().then(() => popup.contains(document.activeElement) || popup.parentElement.focus());
		}}
		onCloseAutoFocus={(ev) => {
			ev.preventDefault();
			tick().then(() => button?.focus({ preventScroll: true }));
		}}
		class="side:p-1! phone:p-2 bg-background top-(--free-top,0px) left-0 block h-(--free,100dvh) max-w-none translate-x-0 translate-y-0 rounded-none ring-0 transition-none data-closed:animate-none data-open:animate-none sm:max-w-none"
		style={free.style}
	>
		<Dialog.Title class="sr-only">{clientName(c)}</Dialog.Title>
		<div bind:this={popup} class="h-full"></div>
	</Dialog.Content>
</Dialog.Root>

<div bind:this={home}>
	<div bind:this={box} class="h-full">
		<!-- manual: the arrow keys open no console on their way -->
		<Tabs.Root bind:value={() => tab, choose} activationMode="manual" class="block h-full">
			<!-- the footer of the other tab makes no room -->
			<Card.Root
				bind:ref={card}
				class={['scroll-mt-4', (room || tab !== 'install') && 'pb-(--card-spacing)!', room && 'side:gap-1! phone:gap-1 h-full gap-3 overflow-visible rounded-none bg-transparent p-0! ring-0']}
			>
				<Card.Header class={['side:gap-x-3 flex flex-wrap items-center gap-x-1 gap-y-2 md:gap-x-3', room && 'side:pr-10 px-0 md:pr-10']}>
					<Tabs.List class={['order-1 shrink-0 cursor-default', !flat && 'phone:h-11!']} aria-label="What the machine does">
						{@render trigger('screen', 'Screen', !there && !seen)}
						{@render trigger('console', 'Console', !shell)}
						{#if !noQuick(c)}{@render trigger('install', name || 'Quick install', !ready)}{/if}
					</Tabs.List>
					{#if room}<span class="order-1 min-w-0 flex-1 truncate font-medium max-lg:hidden">{clientName(c)}</span>{/if}
					<BootBar {c} {onpress} {back} {flat} />
					{#if !room}
						<Button bind:ref={button} variant="outline" size="icon-sm" class="phone:size-11 side:order-3 side:ml-0 order-2 ml-auto touch-manipulation md:order-3 md:ml-0" aria-label="Make it large" title="Make it large" onclick={enlarge}><MaximizeIcon class="size-3.5 phone:size-5" /></Button>
					{/if}
				</Card.Header>
				<Tabs.Content value="screen" class={['outline-none', room && 'min-h-0 flex-1']}>
					<Screen
						bind:this={screen}
						bind:there
						bind:shell
						{c}
						large={room}
						restarts={step === 'done' || (atScreen(c) && c.install?.state === 'done')}
						onpress={() => {
							used();
							onpress();
						}}
					/>
				</Tabs.Content>
				<Tabs.Content value="console" class={['outline-none', room && 'min-h-0 flex-1']}>
					<Card.Content class={room ? 'h-full px-0' : ''}>
						{#if opened}<Console bind:this={terminal} mac={c.mac} linux={shell} shown={tab === 'console'} large={room} />{/if}
					</Card.Content>
				</Tabs.Content>
				<Tabs.Content value="install" class={['outline-none', room && 'mx-auto w-full max-w-4xl min-h-0 flex-1 overflow-y-auto']}>
					<QuickInstall bind:step bind:name {c} {details} onscripts={scripts} />
				</Tabs.Content>
			</Card.Root>
		</Tabs.Root>
	</div>
</div>
