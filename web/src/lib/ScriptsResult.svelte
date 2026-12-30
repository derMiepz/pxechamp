<script>
	// How the post-install scripts of a new system went (scriptsJSON in report.go), and their output.
	import { api } from '#lib/api.js';
	import { scriptsText } from '#lib/format.js';
	import LogLines from '#lib/LogLines.svelte';
	import { Button } from '#lib/components/ui/button/index.js';

	// details: of the machine, open: whether the output shows, always: it does, without a button
	let { mac, details, open = $bindable(false), always = false } = $props();
	const installed = $derived(details.installed);
	const state = $derived(installed.scripts.state);
	// it comes only when something went wrong, and goes with the old logs
	const log = $derived(details.boots.find((b) => b.result === 'scripts' && Date.parse(b.at) >= Date.parse(installed.at))?.log);
</script>

<span class={state === 'failed' ? 'text-destructive' : ''}>{scriptsText(installed.scripts)}</span>
{#if log}
	{#if !always}<Button variant="outline" size="sm" class="phone:h-11 my-1 flex" aria-expanded={open} onclick={() => (open = !open)}>{open ? 'Hide output' : 'Show output'}</Button>{/if}
	{#if open || always}
		{#await api.get(`/v1/machines/${mac}/logs/${log}`) then lines}<LogLines {lines} />
		{:catch e}<p role="status" class="text-destructive">{e.message}</p>{/await}
	{/if}
{:else if state !== 'waiting'}
	<span class="text-muted-foreground block text-sm break-words">Output on the new system: /var/log/cloud-init-output.log</span>
{/if}
