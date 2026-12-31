<script>
	// What a machine starts next, and the button that reboots it into that, or wakes it up: in the bar of its box
	// (MachineCard.svelte), two parts of its row and a line below when there is something to say.
	import { run } from '#lib/store.svelte.js';
	import { api } from '#lib/api.js';
	import { LATE, NETWORK_FIRST, clientName, connected, installName, nextProblem, startsUntil } from '#lib/format.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import NextBoot from '#lib/NextBoot.svelte';
	import RotateIcon from '@lucide/svelte/icons/rotate-cw';

	// onpress: somebody starts something. back(): gives the keyboard to the machine again, false: it was not there
	// flat: on a phone held sideways the height is for the picture
	let { c, onpress, back, flat = false } = $props();
	const name = $derived(clientName(c));

	// from the menu it starts at once
	let starting = $state(false);
	async function start() {
		onpress();
		starting = true;
		back();
		await run(() => api.post(`/v1/machines/${c.mac}/now`), `Starting ${c.next.label}`);
		starting = false;
	}

	// a Linux or Windows Setup runs there: it reboots, after a question
	let asking = $state(false);
	const writes = $derived(['started', 'loading', 'writing'].includes(c.install?.state));
	const reboot = () => (onpress(), run(() => api.post(`/v1/machines/${c.mac}/restart`), `${name} reboots`));
	// until it is back in the menu, also for who opens the page meanwhile
	let rebooting = $state(false);
	$effect(() => {
		const left = c.awaits?.restart ? new Date(c.awaits.since).getTime() + LATE - Date.now() : 0;
		rebooting = left > 0;
		const timer = setTimeout(() => (rebooting = false), left);
		return () => clearTimeout(timer);
	});

	// it was woken here: for 2 minutes no word that nothing came. The button is there again after 5 seconds, for another try
	const WAKES = 2 * 60_000;
	let waking = $state(false), pressed = $state(false), timer;
	$effect(() => {
		const left = c.wake && c.wake.came !== 'disk' ? new Date(c.wake.at).getTime() + WAKES - Date.now() : 0;
		waking = left > 0;
		const timer = setTimeout(() => (waking = false), left);
		return () => clearTimeout(timer);
	});
	$effect(() => () => clearTimeout(timer));
	function wake() {
		onpress();
		pressed = true;
		timer = setTimeout(() => (pressed = false), 5000);
		run(() => api.post(`/v1/machines/${c.mac}/wake`), `Waking up ${name}`);
	}
	const woke = $derived(
		!c.wake || waking || c.wake.came === 'network' ? '' // from the network the menu comes, one sees that
			: c.wake.came === 'disk' ? `It started from its disk. ${NETWORK_FIRST}`
			: 'No answer yet. In its BIOS setup turn on Wake-on-LAN and turn off ErP.'
	);

	// it loads or starts something that will connect. Nobody knows whether any other machine is off, so that one can be woken
	let loads = $state(false);
	$effect(() => {
		const left = startsUntil(c) - Date.now();
		loads = left > 0;
		const timer = setTimeout(() => (loads = false), left);
		return () => clearTimeout(timer);
	});
	// Quick install whose screen is not shown here: that is off in the settings
	const installs = $derived(!c.awaits && !!c.install && !['starting', 'done', 'failed'].includes(c.install.state));

	const linux = $derived(!!c.awaits?.here || !!c.awaits?.setup || rebooting);
	const grub = $derived(c.found?.state === 'menu' || c.found?.state === 'reboots'); // nothing is lost there, so no question
	const can = $derived(linux || grub || starting || (c.screen && !!c.next));
</script>

<ConfirmDialog bind:open={asking} title="Reboot {name}?" confirm="Reboot" keep="Cancel" Icon={RotateIcon} onconfirm={reboot} onCloseAutoFocus={(ev) => back() && ev.preventDefault()}>
	{#if writes}
		<strong class="text-destructive block pb-2">{c.install.unattended ? c.last.label : installName(c)} is writing to its disk right now. Nothing on that disk will start after this.</strong>
	{:else if c.awaits?.setup && !c.install}
		<strong class="text-destructive block pb-2">Does it copy files already? Then nothing on that disk will start after this.</strong>
	{/if}
	{c.last?.label ?? 'A Linux'} runs there. What is not saved is lost, and an installation breaks off.
	After that {c.next ? `${c.next.label} starts` : 'the boot menu waits for you'}{c.arch === 'bios' ? ', unless the machine starts from its disk first' : ''}.
</ConfirmDialog>

<div class="side:order-2 side:ml-auto side:basis-0 side:grow order-3 flex min-w-0 basis-full justify-end gap-2 md:order-2 md:ml-auto md:basis-auto">
	<div class={['min-w-0 flex-1 md:w-60 md:flex-none', flat ? '[&_[data-slot=combobox-input-group]]:h-9' : 'phone:[&_[data-slot=combobox-input-group]]:h-11']}><NextBoot {c} onclose={back} /></div>
	{#if can}<Button class={['touch-manipulation', flat ? 'h-9' : 'phone:h-11']} variant={c.next ? 'default' : 'outline'} loading={rebooting || starting || c.found?.state === 'reboots'} onclick={() => (grub ? reboot() : linux ? (asking = true) : start())}>{linux || grub ? 'Reboot' : 'Start'}</Button>
	{:else if !connected(c) && (waking || (!loads && !installs))}<Button class={['touch-manipulation', flat ? 'h-9' : 'phone:h-11']} variant={c.next ? 'default' : 'outline'} loading={pressed} onclick={wake}>Wake up</Button>{/if}
</div>
{#if c.next?.problem}
	<p class="text-warning order-4 basis-full text-xs">{nextProblem(c)}</p>
{/if}
{#if woke}
	<p class="text-muted-foreground order-4 basis-full text-xs" role="status">{woke}</p>
{/if}
