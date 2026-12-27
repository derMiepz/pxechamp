<script>
	// The last hardware test of a machine: how it goes while it runs, then its result.
	import { ago, dateTime } from '#lib/format.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Progress } from '#lib/components/ui/progress/index.js';

	let { test } = $props();

	const running = $derived(test.state === 'running' && !test.silent);
	const [result, color] = $derived.by(() => {
		if (test.failures.length) return [test.state === 'running' ? 'Failed already' : 'Failed', 'text-destructive'];
		if (test.silent) return ['No result', 'text-destructive'];
		if (test.state === 'stopped') return ['Stopped at the machine, no result', 'text-warning'];
		if (test.state === 'ended') return ['Ended by itself, no result', 'text-warning'];
		const passed = test.state === 'running' ? 'Passed so far' : 'Passed';
		return test.warnings.length ? [`${passed}, with warnings`, 'text-warning'] : [passed, 'text-success'];
	});

	const duration = (min) => (min < 60 ? `${min} min` : `${Math.floor(min / 60)} h${min % 60 ? ` ${min % 60} min` : ''}`);
	const ran = $derived(Math.floor(test.seconds / 60));
	const left = $derived(Math.ceil(test.minutes - test.seconds / 60));
	const health = { fail: ['FAIL', 'text-destructive'], warn: ['WARN', 'text-warning'], ok: ['OK', 'text-success'] };
</script>

{#snippet row(label, value)}
	<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
		<dt class="text-muted-foreground">{label}</dt>
		<dd class="min-w-0 break-words">{value}</dd>
	</div>
{/snippet}

<Card.Root>
	<Card.Header>
		<Card.Title>Hardware test</Card.Title>
		{#if !running}<Card.Description>{dateTime(test.at)} · {ago(test.at)}</Card.Description>{/if}
	</Card.Header>
	<Card.Content class="space-y-3 text-sm">
		<p class="text-xl font-medium {color}">{result}</p>
		{#if test.silent}
			<p>No word since {dateTime(test.at)}. Look at the machine: it froze, restarted, was turned off or lost its network.</p>
		{/if}
		{#if test.failures.length + test.warnings.length}
			<ul class="space-y-1">
				{#each test.failures as text, i (i)}<li class="text-destructive break-words">{text}</li>{/each}
				{#each test.warnings as text, i (i)}<li class="text-warning break-words">{text}</li>{/each}
			</ul>
		{/if}
		{#if running}
			<div class="space-y-1.5">
				<Progress value={Math.min(test.seconds, test.minutes * 60)} max={test.minutes * 60} aria-label="Hardware test" />
				<p class="text-muted-foreground flex justify-between">
					<span>{duration(ran)} of {duration(test.minutes)}</span>
					<span>{left > 0 ? `${duration(left)} left` : 'Finishing'}</span>
				</p>
			</div>
		{/if}
		<dl class="divide-y">
			{#if !running}{@render row('Tested for', `${duration(ran)} of ${duration(test.minutes)}`)}{/if}
			{@render row('CPU temperature', test.hottest ? `${running && test.temp ? `${test.temp} °C now, ` : ''}${test.hottest} °C highest` : 'Not reported')}
			{#each test.disks as d, i (i)}
				{@const [word, color] = health[d.health] ?? ['Health not reported', 'text-muted-foreground']}
				<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
					<dt class="text-muted-foreground">Disk {d.name}</dt>
					<dd class="min-w-0 break-words">
						<span class={color}>{word}</span>{d.model ? ` · ${d.model}` : ''}
						{#if d.values}<span class="text-muted-foreground block">{d.values}</span>{/if}
					</dd>
				</div>
			{/each}
		</dl>
	</Card.Content>
</Card.Root>
