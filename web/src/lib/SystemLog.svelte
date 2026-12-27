<script>
	// A log that the server gives as text: what the Linux that a client booted has said since its start
	// (handleMessages), read from the machine now, or the log of the server. bad: finds the lines for "Errors only"
	import { onMount, tick } from 'svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import DownloadIcon from '@lucide/svelte/icons/download';
	import ExternalLinkIcon from '@lucide/svelte/icons/external-link';
	import RefreshIcon from '@lucide/svelte/icons/refresh-cw';

	let { url, name, here = true, label = 'Messages of the system', noAnswer = 'The machine did not answer.', bad } = $props();
	const MOST = 5000; // lines, for a phone; the file has all
	let all = $state(''), onlyBad = $state(false), loading = $state(false), failed = $state(false), box = $state();

	const text = $derived(onlyBad ? all.split('\n').filter((l) => bad.test(l)).join('\n') : all);

	async function read() {
		loading = true;
		const r = await fetch(url).catch(() => null);
		failed = !r?.ok;
		if (!failed) all = (await r.text()).trimEnd().split('\n').slice(-MOST).join('\n');
		loading = false;
		await tick();
		if (box) box.scrollTop = box.scrollHeight; // the newest ones
	}
	onMount(read);
</script>

{#snippet tool(label, Icon, props)}
	<Button variant="ghost" size="icon-sm" class="phone:size-11 touch-manipulation" aria-label={label} title={label} disabled={!here} {...props}><Icon class="size-4" /></Button>
{/snippet}

<div class="grid gap-2">
	{#if failed}<p role="status" class="text-destructive text-sm">{noAnswer}</p>{/if}
	{#if text}
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<pre bind:this={box} role="region" aria-label={label} tabindex="0" class="focus-visible:ring-ring/50 max-h-96 overflow-y-auto overscroll-contain rounded-md border p-2 font-mono text-xs break-words whitespace-pre-wrap outline-none focus-visible:ring-3">{text}</pre>
	{:else if onlyBad}
		<p class="text-muted-foreground text-sm">No errors.</p>
	{/if}
	<div class="flex items-center gap-1">
		{#if loading}<Spinner class="mx-2" />{:else}{@render tool('Read again', RefreshIcon, { onclick: read })}{/if}
		{@render tool('Open as text', ExternalLinkIcon, { href: url, target: '_blank' })}
		{@render tool('Save as a file', DownloadIcon, { href: url, download: `${name}.txt` })}
		{#if bad}<Label class="phone:min-h-11 ml-auto text-sm font-normal"><Checkbox bind:checked={onlyBad} /> Errors only</Label>{/if}
	</div>
</div>
