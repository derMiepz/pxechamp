<script>
	// A newer release of PXEChamp: what to do depends on how this one was installed (upgrade.go).
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import { toast } from 'svelte-sonner';
	import { copy } from '#lib/copy.js';
	import { clientName, LATE } from '#lib/format.js';
	import { data, run } from '#lib/store.svelte.js';
	import { upgrade } from '#lib/upgrade.js';
	import { progressText } from '#lib/image.js';
	import CopyIcon from '@lucide/svelte/icons/copy';
	import UpgradeIcon from '@lucide/svelte/icons/circle-arrow-up';

	const u = $derived(data.upgrade);
	const version = $derived(data.about.build.version);

	// the machines that need the server now: they load, start or install
	const since = (t, ms) => Date.now() - Date.parse(t) < ms;
	const needs = (c) =>
		(c.install && !['done', 'failed'].includes(c.install.state)) ||
		c.last?.result === 'loading' ||
		(c.awaits && (c.awaits.windows ? since(c.last?.at, 60 * 60_000) && (c.awaits.setup || since(c.awaits.since, LATE)) : !c.awaits.seen && since(c.awaits.since, LATE)));
	let names = $state([]);
	let asking = $state(false);
	let starting = $state(false);

	async function start() {
		starting = true;
		await run(() => upgrade(version));
		starting = false;
	}
	function click() {
		names = data.clients.filter(needs).map(clientName);
		if (names.length) asking = true;
		else start();
	}
</script>

{#if u}
	<Card.Root>
		<Card.Header>
			<Card.Title>PXEChamp {u.version} is out</Card.Title>
			<Card.Description>You have {version}. <a href={u.url} target="_blank" rel="noreferrer" class="hover:text-link underline underline-offset-4">What is new</a></Card.Description>
			{#if u.by === 'web'}
				<Card.Action><Button class="phone:h-11" loading={starting || u.busy} onclick={click}><UpgradeIcon /> Upgrade</Button></Card.Action>
			{:else}
				<Card.Action>
					<Button variant="outline" class="phone:h-11" onclick={() => (copy(u.command) ? toast.success('Copied') : toast.error('The browser did not copy it'))}><CopyIcon /> Copy</Button>
				</Card.Action>
			{/if}
		</Card.Header>
		{#if u.by !== 'web' || u.busy || u.error}
			<Card.Content class="grid gap-3 text-sm">
				{#if u.by !== 'web'}
					<pre class="bg-muted rounded-md p-3 font-mono text-xs break-words whitespace-pre-wrap">{u.command}</pre>
					{#if u.by === 'container'}
						<p class="text-muted-foreground">Add your own options to the last command. With Compose: <code class="font-mono text-xs">docker compose pull && docker compose up -d</code></p>
					{/if}
				{:else if u.busy}
					<p class="text-muted-foreground" role="status"><span class="tabular-nums">{progressText({ id: 'pxechamp', status: 'updating', progress: u.progress ?? { phase: 'downloading' } })}</span><br />Then PXEChamp restarts, and this page comes back by itself.</p>
				{:else}
					<p class="text-destructive break-words whitespace-pre-line" role="alert">The upgrade failed, you still have {version}: {u.error}</p>
				{/if}
			</Card.Content>
		{/if}
	</Card.Root>
	<ConfirmDialog bind:open={asking} title="Upgrade now?" confirm="Upgrade" keep="Cancel" Icon={UpgradeIcon} onconfirm={start}>
		{names.join(', ')}: loading or installing right now. The upgrade breaks that off.
	</ConfirmDialog>
{/if}
