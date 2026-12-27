<script>
	// The last hardware tests of a machine, the newest first: that one is open, the others fold.
	import { ago, dateTime } from '#lib/format.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Collapsible from '#lib/components/ui/collapsible/index.js';
	import HardwareTest, { testResult } from '#lib/HardwareTest.svelte';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';

	let { tests } = $props();
	const [result, color] = $derived(testResult(tests[0]));
	const opened = $state({}); // by its time
</script>

<Card.Root id="hardware-tests" class="scroll-mt-4">
	<Card.Header>
		<Card.Title>Hardware tests</Card.Title>
		<Card.Description>{dateTime(tests[0].at)} · {ago(tests[0].at)}</Card.Description>
	</Card.Header>
	<Card.Content>
		<p class="pb-3 text-xl font-medium {color}">{result}</p>
		<HardwareTest test={tests[0]} before={tests.slice(1)} />
		{#each tests.slice(1) as t, i (t.at)}
			{@const [result, color] = testResult(t)}
			<Collapsible.Root bind:open={() => !!opened[t.at], (open) => (opened[t.at] = open)} class="border-t text-sm">
				<Collapsible.Trigger class="focus-visible:ring-ring/50 phone:min-h-11 flex w-full cursor-pointer items-start gap-3 rounded-md py-2.5 text-left outline-none select-none focus-visible:ring-3">
					<span class="grid min-w-0 flex-1 gap-x-4 gap-y-0.5 sm:grid-cols-[9rem_1fr]">
						<span class="text-muted-foreground">{dateTime(t.at)}</span>
						<span class="min-w-0 break-words">
							<span class={color}>{result}</span>{#if !opened[t.at]}{[t.hottest && `${t.hottest} °C`, t.failures[0] ?? t.warnings[0]].filter(Boolean).map((v) => ` · ${v}`).join('')}{/if}
						</span>
					</span>
					<ChevronDownIcon class="mt-0.5 size-4 shrink-0 transition-transform {opened[t.at] ? 'rotate-180' : ''}" />
				</Collapsible.Trigger>
				<Collapsible.Content class="pb-3"><HardwareTest test={t} before={tests.slice(i + 2)} /></Collapsible.Content>
			</Collapsible.Root>
		{/each}
	</Card.Content>
</Card.Root>
