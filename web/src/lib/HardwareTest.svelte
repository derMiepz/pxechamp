<script module>
	// [the result in words, its color]
	export function testResult(test) {
		if (test.state === 'running' && !test.silent) {
			if (test.failures.length) return ['Running, errors found', 'text-destructive'];
			return test.warnings.length ? ['Running, with warnings', 'text-warning'] : ['Running, no errors so far', 'text-success'];
		}
		if (test.failures.length) return ['FAIL', 'text-destructive'];
		if (test.silent) return ['No result', 'text-destructive'];
		if (test.state === 'stopped') return ['Stopped, no result', 'text-warning'];
		if (test.state === 'ended') return ['Ended by itself, no result', 'text-warning'];
		return test.warnings.length ? ['PASS, with warnings', 'text-warning'] : ['PASS', 'text-success'];
	}
</script>

<script>
	// The details of a hardware test: how it goes while it runs, then what it found.
	// before: the tests before it, the newest first
	import { dateTime } from '#lib/format.js';
	import { Progress } from '#lib/components/ui/progress/index.js';
	import ArrowUpIcon from '@lucide/svelte/icons/arrow-up';

	let { test, before } = $props();

	const running = $derived(test.state === 'running' && !test.silent);
	const duration = (min) => (min < 60 ? `${min} min` : `${Math.floor(min / 60)} h${min % 60 ? ` ${min % 60} min` : ''}`);
	const ran = $derived(Math.floor(test.seconds / 60));
	const left = $derived(Math.ceil(test.minutes - test.seconds / 60));
	// what got worse. A longer test gets hotter, so only one of the same length says something
	const hotter = $derived(test.hottest - before.find((t) => t.minutes === test.minutes && t.hottest && ['passed', 'warnings', 'failed'].includes(t.state))?.hottest);
	const bad = (d) => (d.values ? +(d.values.match(/(\d+) (bad sector|media error)/)?.[1] ?? 0) : NaN);
	const moreBad = (d) => bad(d) - bad(before.flatMap((t) => t.disks).find((o) => o.name === d.name && o.model === d.model) ?? {});
	const health = { fail: ['FAIL', 'text-destructive'], warn: ['WARN', 'text-warning'], ok: ['OK', 'text-success'] };
</script>

{#snippet worse(text)}
	<span class="text-warning flex items-center gap-1"><ArrowUpIcon class="size-3.5 shrink-0" />{text}</span>
{/snippet}

{#snippet row(label, value, more)}
	<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
		<dt class="text-muted-foreground">{label}</dt>
		<dd class="min-w-0 break-words">{value}{#if more}{@render worse(more)}{/if}</dd>
	</div>
{/snippet}

<div class="space-y-3 text-sm">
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
		{@render row('CPU temperature', test.hottest ? `${running && test.temp ? `${test.temp} °C now, ` : ''}${test.hottest} °C highest` : 'Not reported', hotter >= 5 && `${hotter} °C hotter than before`)}
		{#each test.disks as d, i (i)}
			{@const [word, color] = health[d.health] ?? ['Health not reported', 'text-muted-foreground']}
			<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
				<dt class="text-muted-foreground">Disk {d.name}</dt>
				<dd class="min-w-0 break-words">
					<span class={color}>{word}</span>{d.model ? ` · ${d.model}` : ''}
					{#if d.values}<span class="text-muted-foreground block">{d.values}</span>{/if}
					{#if moreBad(d) > 0}{@render worse(`${moreBad(d)} more than before`)}{/if}
				</dd>
			</div>
		{/each}
	</dl>
</div>
