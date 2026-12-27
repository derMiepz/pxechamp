<script>
	// The log of a start of a machine, a line each: what the server saw of it (logLine in bootlog.go).
	import { dateTime, formatTime } from '#lib/format.js';

	let { lines } = $props();
</script>

<ol class="grid grid-cols-[auto_auto_1fr] gap-x-3 gap-y-1.5 pt-1 font-mono text-xs">
	{#each lines as l, i (i)}
		<li class="col-span-3 grid grid-cols-subgrid items-baseline">
			<time class="text-muted-foreground" datetime={l.at} title={dateTime(l.at)}>{formatTime(new Date(l.at), '2-digit')}</time>
			<span class="text-muted-foreground">{l.source}</span>
			<span class="min-w-0 break-words {l.bad ? 'text-destructive' : ''}">{l.text}</span>
		</li>
	{/each}
</ol>
