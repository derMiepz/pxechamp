<script>
	// One client: the machine, how its last boot went in plain words, and its next boot.
	import { tick } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { data, load, reloadClients, run, setNextBoot } from '#lib/store.svelte.js';
	import { api } from '#lib/api.js';
	import { NETWORK_FIRST, ago, archs, atScreen, clientName, dateTime, formatTime, installStates, networkLate, scriptsText } from '#lib/format.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import BackLink from '#lib/BackLink.svelte';
	import BootRow from '#lib/BootRow.svelte';
	import EditText from '#lib/EditText.svelte';
	import Fingerprint from '#lib/Fingerprint.svelte';
	import Fold from '#lib/Fold.svelte';
	import Hardware from '#lib/Hardware.svelte';
	import HardwareTests from '#lib/HardwareTests.svelte';
	import { testResult } from '#lib/HardwareTest.svelte';
	import LogLines from '#lib/LogLines.svelte';
	import MachineCard from '#lib/MachineCard.svelte';
	import ScriptsResult from '#lib/ScriptsResult.svelte';
	import SystemLog from '#lib/SystemLog.svelte';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import ArrowLeftIcon from '@lucide/svelte/icons/arrow-left';
	import MonitorIcon from '@lucide/svelte/icons/monitor';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	const mac = $derived(page.params.mac?.toLowerCase()); // it may have booted from another network card since
	const c = $derived(data.clients.find((x) => x.mac === mac) ?? data.clients.find((x) => x.macs.includes(mac)));
	const name = $derived(c && clientName(c));

	// the seconds until it erases its disk. The server tells them with each event, they go on here
	let left = $state(0);
	$effect(() => {
		const n = (left = c?.install?.left ?? 0);
		if (!n) return;
		const end = Date.now() + n * 1000;
		const tick = setInterval(() => (left = Math.max(0, Math.ceil((end - Date.now()) / 1000))), 200);
		return () => clearInterval(tick);
	});

	// "2 min ago" moves on
	$effect(() => {
		const tick = setInterval(reloadClients, 60_000);
		return () => clearInterval(tick);
	});

	// every client event reloads the clients: c is a new object then, and the log comes along
	let log = $state(null);
	let details = $state({ boots: [], installed: null, hwtests: [] });
	$effect(() => {
		if (!c) return;
		let old = false;
		api.get(`/v1/machines/${c.mac}/log`).then((l) => old || (log = l), () => {});
		api.get(`/v1/machines/${c.mac}`).then((d) => old || (details = d), () => {});
		return () => (old = true);
	});

	// what the machine starts, or started last: its label is the name and the version
	const image = $derived(
		data.entries.filter((e) => `${c?.last?.label} `.startsWith(`${e.name} `)).toSorted((a, b) => b.name.length - a.name.length)[0]
	);
	const newTest = $derived(!!c?.hwtest && Date.now() - Date.parse(c.hwtest.at) < 86400_000);
	const testDay = $derived(newTest && new Date(c.hwtest.at).getDate() === new Date().getDate() ? 'today' : 'yesterday');
	const failed = $derived(['broken', 'skipped'].includes(c?.last?.result));
	const error = $derived(failed && log?.findLast((l) => l.source === 'iPXE' && l.bad)?.text);

	const FEW = 8;
	let allBoots = $state(false);
	let scriptsOpen = $state(false); // their output, in the history
	const scriptsFailed = $derived(details.installed?.scripts?.state === 'failed' && Date.now() - Date.parse(details.installed.at) < 86400_000);

	// open by itself when something went wrong, until somebody opens or closes it
	let logOpen = $state(null);
	const boot = $derived(c?.last?.at);
	let logOf = $derived((boot, 'pxechamp')); // another boot has other messages

	// the post-install scripts belong to the last boot while that is the installation. When the firmware starts the network first,
	// the new system starts from here: for a day, as the server does not list the same start twice
	const scriptsHere = $derived.by(() => {
		const i = details.installed;
		if (!i?.scripts || !c?.last) return false;
		const since = (b) => Date.parse(b.at) - Date.parse(i.at);
		return since(c.last) <= 0 || (since(c.last) < 86400_000 && c.last.label === data.entries.find((e) => e.id === 'local')?.name && !details.boots.some((b) => b.result !== 'scripts' && since(b) > 0));
	});
	let scriptsPicked = $state(false);
	// what the system has said stays readable when its machine goes
	const logs = $derived([
		{ id: 'pxechamp', label: 'PXEChamp', there: !!log?.length, none: 'Nothing about the last boot' },
		{ id: 'system', label: 'System', there: !!c?.awaits?.here || (logOf === 'system' && !scriptsPicked), none: 'Only while a Linux from PXEChamp runs' },
		{ id: 'scripts', label: 'Scripts', there: scriptsHere, none: details.installed?.scripts ? 'Those of the last installation are in the history' : 'No scripts ran in the last installation' }
	]);
	const logShown = $derived((logs.find((l) => l.there && l.id === (scriptsPicked ? 'scripts' : logOf)) ?? logs.find((l) => l.there))?.id ?? '');
	const showLog = $derived(logOpen ?? (!!logShown && (failed || (!!c && !c.last && !c.ip))));
	function pickLog(v) {
		scriptsPicked = v === 'scripts';
		if (!scriptsPicked) logOf = v;
	}
	async function showScripts(ev) {
		ev?.preventDefault();
		if (scriptsHere) scriptsPicked = logOpen = true;
		else scriptsOpen = true;
		await tick();
		document.getElementById(scriptsHere ? 'log' : 'history')?.scrollIntoView({ behavior: 'smooth' });
	}

	// a start that was asked for on this page may scroll it
	let acted = 0;
	const act = () => (acted = Date.now());
	const follow = () => Date.now() - acted < 60_000;

	const put = async (what) => {
		await api.put(`/v1/machines/${c.mac}`, what);
		await load().catch(() => {}); // it is saved
	};

	let removing = $state(false);
	const remove = () =>
		run(async () => {
			await api.del(`/clients/${c.mac}`);
			await goto('/');
		}, `${name} deleted`);

	const count = (n, unit) => `${n} ${unit}${n === 1 ? '' : 's'}`;
	// how the last boot went: [result, what that means, color]
	const outcome = $derived.by(() => {
		if (!c) return [];
		if (c.added) return ['Not booted yet', `Turn on network boot in its BIOS setup and put the network first in the boot order. Then wake it up or restart it.`];
		if (!c.last && c.ip) return ['Menu shown'];
		if (!c.last)
			return [
				'Boot started',
				'The machine has not reached the boot menu.' +
					(c.arch === 'bios' ? '' : data.settings?.secure_boot
							? ' If Secure Boot is on there, its firmware may need a change. If it is off, turn it off in the settings here too.'
							: ' Turn off Secure Boot there, or turn it on in the settings here.'),
				'',
				c.arch === 'bios' ? '' : 'network#secure-boot'
			];
		const { label, result, reason } = c.last;
		if (atScreen(c) && ['loading', 'writing'].includes(c.install?.state)) return [`${installStates[c.install.state]} · ${c.install.percent} %`];
		if (atScreen(c) && (result === 'installed' || c.install?.state === 'done'))
			return [result ? 'Installed' : 'Started', `Some minutes after its restart, Home Assistant is at http://homeassistant.local.${networkLate(c) ? ` ${NETWORK_FIRST}` : ''}`];
		if (result === 'loading') return ['Loading'];
		if (result === 'loaded') return ['Loaded', "PXEChamp can't see whether it started."];
		// while the card of Quick install shows the end, it says this
		if (result === 'installed') return ['Installed', networkLate(c) && !c.install ? NETWORK_FIRST : ''];
		if (result === 'skipped')
			return ['Skipped', `${reason}.`, 'text-destructive'];
		if (result === 'broken') {
			const [, file, sent, size] = reason.match(/^(.+): (.+) of (.+)$/) ?? [];
			return [
				'Boot failed',
				file
					? `The download stopped at ${sent} of ${size} (${file}). The machine may have been turned off or lost its network.`
					: `${reason}.`,
				'text-destructive'
			];
		}
		return ['Started', "PXEChamp can't see how it goes on."];
	});
</script>

<svelte:head><title>{c ? `${name} · ` : ''}PXEChamp</title></svelte:head>

<!-- label left, value right (stacked on narrow screens) -->
{#snippet row(label, value, note, color = '')}
	<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
		<dt class="text-muted-foreground">{label}</dt>
		<dd class="min-w-0 break-words">
			<span class={color}>{value}</span>
			{#if note}
				<span class="text-muted-foreground block">{note}</span>
			{/if}
		</dd>
	</div>
{/snippet}

{#snippet lastBoot()}
	<Card.Root id="last-boot" class="scroll-mt-4">
		<Card.Header><Card.Title>Last boot</Card.Title></Card.Header>
		<Card.Content>
			<dl class="divide-y text-sm">
				{#if c.last}
					{@render row('Image', c.last.label)}
					{@render row('Time', `${dateTime(c.last.at)} · ${ago(c.last.at)}`)}
				{/if}
				{@render row('Result', outcome[0], outcome[1], outcome[2], outcome[3])}
				{#if error}{@render row('iPXE error', error)}{/if}
				{#if image?.login}{@render row('Login', image.login)}{/if}
				{#if image?.note}{@render row('Note', image.note[0].toUpperCase() + image.note.slice(1))}{/if}
			</dl>
			<div id="log" class="scroll-mt-4">
				<!-- not known yet: only its room -->
				<Fold title="Log" description={!log ? '\u00a0' : logShown ? count(log.length, 'line') : 'No logs'} open={showLog} onchange={(open) => (logOpen = open)} class="border-t" triggerClass="py-2.5" titleClass="text-sm">
					<!-- a click on the selected one would clear it -->
					<ToggleGroup.Root type="single" variant="outline" size="sm" aria-label="Log of" class="cursor-default pt-1 pb-3" bind:value={() => logShown, (v) => v && pickLog(v)}>
						{#each logs as { id, label, there, none } (id)}
							<ToggleGroup.Item value={id} class="phone:h-11 px-3 text-xs disabled:pointer-events-auto disabled:hover:bg-transparent" disabled={!there} title={there ? undefined : none}>{label}</ToggleGroup.Item>
						{/each}
					</ToggleGroup.Root>
					{#if logShown === 'scripts'}
						<div class="text-sm"><ScriptsResult mac={c.mac} {details} always /></div>
					{:else if logShown === 'system'}
						<SystemLog url="/api/clients/{c.mac}/messages" {name} here={!!c.awaits?.here} />
					{:else if logShown}
						<LogLines lines={log} />
					{/if}
				</Fold>
			</div>
		</Card.Content>
	</Card.Root>
{/snippet}

{#if c && data.loaded}
	<ConfirmDialog bind:open={removing} title="Delete {name}?" keep="Cancel" onconfirm={remove}>
		What PXEChamp knows about it is deleted. When it boots from the network again, it is back as a new machine.
	</ConfirmDialog>
	<BackLink href="/">Machines</BackLink>

	<Card.Root>
		<Card.Header>
			<Card.Title class="min-w-0">
				<EditText id="name {c.mac}" label="Name" value={c.name} empty={clientName({ ...c, name: '' })} max={64} save={(name) => put({ name })} class="text-xl leading-snug font-medium md:text-xl" />
			</Card.Title>
			<Card.Action>
				<Button variant="ghost" size="icon-sm" class="phone:size-11" aria-label="Delete {name}" title="Delete" onclick={() => (removing = true)}><TrashIcon /></Button>
			</Card.Action>
			{#if c.plan}
				<Card.Description>
					Installs {c.plan.system} at its next boot, until {dateTime(c.plan.until)}. Erases {c.plan.disk}.
					<!-- as the words around it, a Button makes the line higher on a phone. after: for a finger -->
					<button type="button" class="text-link focus-visible:ring-ring/50 relative rounded-sm underline underline-offset-2 outline-none after:absolute after:-inset-x-2 after:-inset-y-3 focus-visible:ring-3" onclick={() => run(() => setNextBoot(c.mac, null), 'Cancelled. Nothing was erased.')}>Cancel</button>
				</Card.Description>
			{:else if c.install?.stops}
				<Card.Description class="grid justify-items-start gap-2">
					<p>Installs {c.install.system}. Erases {c.install.erases} {#if left}in <span class="text-destructive font-medium whitespace-nowrap tabular-nums">{left} s</span>.{:else if c.install.state === 'auto'}now.{:else}when the image is loaded.{/if}</p>
					<Button variant="destructive" class="max-sm:h-12 max-sm:w-full" onclick={() => run(() => setNextBoot(c.mac, null), 'Cancelled. Nothing was erased.')}>Cancel</Button>
				</Card.Description>
			{:else if c.stopped}
				<Card.Description class="text-destructive break-words">Did not install itself: {c.stopped}.</Card.Description>
			{/if}
			<!-- the card Last boot stays where it is and has the reason -->
			{#if failed}<Card.Description><a href="#last-boot" class="text-destructive phone:py-2 inline-block break-words underline underline-offset-4">{outcome[0]}: {c.last.label}</a></Card.Description>{/if}
			{#if scriptsFailed}<Card.Description><a href={scriptsHere ? '#log' : '#history'} onclick={showScripts} class="text-destructive phone:py-2 inline-block break-words underline underline-offset-4">Post-install scripts: {scriptsText(details.installed.scripts)}</a></Card.Description>{/if}
			{#if newTest}
				{@const [result, color] = testResult(c.hwtest)}
				<Card.Description><a href="#hardware-tests" class="{color} phone:py-2 inline-block break-words underline underline-offset-4">Hardware test: {result}{result.startsWith('Running') ? '' : ` · ${testDay} ${formatTime(new Date(c.hwtest.at))}`}</a></Card.Description>
			{/if}
		</Card.Header>
		<Card.Content>
			<dl class="divide-y text-sm">
				<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
					<dt class="text-muted-foreground">Notes</dt>
					<dd class="min-w-0">
						<EditText id="notes {c.mac}" label="Notes" value={c.notes} empty="Add a note" max={1000} long save={(notes) => put({ notes })} class="text-sm font-normal md:text-sm" />
					</dd>
				</div>
				{#if c.name && c.hostname}{@render row('Hostname', c.hostname)}{/if}
				{#if c.model}{@render row('Model', c.model)}{/if}
				{#if c.serial}{@render row('Serial number', c.serial)}{/if}
				{@render row('IP', c.ip || '0.0.0.0')}
				{@render row('MAC', `${c.mac} · ${c.maker || 'Unknown'}`)}
				{#if c.macs.length}{@render row('Other MACs', c.macs.join(', '))}{/if}
				{@render row('Firmware', archs[c.arch] ?? 'Unknown')}
				{@render row(c.added ? 'Added' : 'Last seen', `${dateTime(c.last_seen)} · ${ago(c.last_seen)}`)}
			</dl>
		</Card.Content>
	</Card.Root>

	{#key c.mac}<MachineCard {c} {details} onscripts={showScripts} {follow} onpress={act} />{/key}

	{@render lastBoot()}

	{#if details.hardware !== undefined}<Hardware hardware={details.hardware} {name} />{/if}
	{#if c.hwtest}<HardwareTests tests={[c.hwtest, ...details.hwtests]} />{/if}

	{#if details.boots.length || details.installed}
		<Card.Root id="history" class="scroll-mt-4">
			<Card.Header><Card.Title>History</Card.Title></Card.Header>
			<Card.Content>
				<div class="divide-y text-sm">
					{#if details.installed}
						{@const i = details.installed}
						<dl>{@render row(i.system === 'Home Assistant OS' ? 'Installed' : i.system.startsWith('Windows') ? 'Unattended' : 'Quick install', `${i.system} · ${i.hostname}`, dateTime(i.at))}
							{#if i.scripts}
								<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
									<dt class="text-muted-foreground">Post-install scripts</dt>
									<dd class="min-w-0 break-words"><ScriptsResult mac={c.mac} {details} bind:open={scriptsOpen} /></dd>
								</div>
							{/if}</dl>
					{/if}
					{#each allBoots ? details.boots : details.boots.slice(0, FEW) as b (c.mac + (b.log ?? b.at))}
						<BootRow mac={c.mac} boot={b} />
					{/each}
				</div>
				{#if !allBoots && details.boots.length > FEW}
					<Button variant="outline" size="sm" class="phone:h-11 mt-2" onclick={() => (allBoots = true)}>Show all {details.boots.length}</Button>
				{/if}
			</Card.Content>
		</Card.Root>
	{/if}

	{#if c.needs_key && data.secureBootKey}
		<Card.Root>
			<Card.Header>
				<Card.Title>Enroll the Secure Boot key of PXEChamp</Card.Title>
				<Card.Description>Optional. Then the boot menu of this machine shows in the browser, too.</Card.Description>
			</Card.Header>
			<Card.Content>
				<ol class="list-decimal space-y-1.5 pl-5 text-sm">
					<li>In the boot menu pick “Enroll the Secure Boot key of PXEChamp”, below the tools, and press e.</li>
					<li>In the blue screen press any key within 10 seconds.</li>
					<li>Enroll key from disk, iPXE, pxechamp.cer</li>
					<li>View key 0: compare the fingerprint. If it differs, turn the machine off.<br /><Fingerprint /></li>
					<li>Continue, Yes, Reboot</li>
				</ol>
			</Card.Content>
		</Card.Root>
	{/if}
{:else if data.loaded}
	<Empty.Root>
		<Empty.Header>
			<Empty.Media variant="icon"><MonitorIcon /></Empty.Media>
			<Empty.Title>Machine not found</Empty.Title>
		</Empty.Header>
		<Empty.Content><Button variant="outline" href="/"><ArrowLeftIcon /> Machines</Button></Empty.Content>
	</Empty.Root>
{/if}
