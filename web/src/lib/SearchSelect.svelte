<script>
	// One of many: a combobox that filters while you type. Only a chosen item calls onpick.
	import { matches } from '#lib/format.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Combobox from '#lib/components/ui/combobox/index.js';
	import { Separator } from '#lib/components/ui/separator/index.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';
	import XIcon from '@lucide/svelte/icons/x';
	import { flushSync, tick, untrack } from 'svelte';

	// items: [{ value, label, variant, category, tags, advanced, fixed, disabled, wraps }]; those with a variant are listed below their
	// label as the heading; heading and row: other words for these two, only in the open list. The category stands on
	// the right, or the note in its place, the search looks at the tags too, which are not shown.
	// The advanced ones come last, below a row that shows them; the search finds them anyway. Below the fixed ones, the
	// first, is a line. wraps: a long label takes a second line
	// onclear: takes the choice back, a × in place of the chevrons does it. quiet: with a mouse plain text until it is
	// pointed at or used. warning: a triangle behind the text, that says it
	// onclose: the list has closed, and the field still has the keyboard
	let { items, value, onpick, onclear, onclose, clearLabel, quiet = false, warning = '', class: className, ...inputProps } = $props();
	const quietClass =
		'[@media(hover:hover)]:[&:not(:hover,:has(:focus-visible,[aria-expanded=true]))]:border-transparent [@media(hover:hover)]:[&:not(:hover,:has(:focus-visible,[aria-expanded=true]))]:bg-transparent! ' +
		'[@media(hover:hover)]:[&:not(:hover,:has(:focus-visible,[aria-expanded=true]))_[data-slot=combobox-trigger]]:opacity-0';
	let open = $state(false);
	let search = $state('');
	const full = (i) => (i.variant ? `${i.label} · ${i.variant}` : i.label);
	const headingOf = (i) => i.heading ?? (i.variant && i.label);
	const query = $derived(search.trim().toLowerCase());
	const found = $derived(items.filter((i) => matches(search, full(i), i.category, i.tags)));
	// neighbours with the same heading in one group, everything else on its own
	const group = (items) =>
		items.reduce((list, i) => {
			const last = list.at(-1)?.[0];
			if (last && headingOf(i) && headingOf(last) === headingOf(i)) list.at(-1).push(i);
			else list.push([i]);
			return list;
		}, []);
	const groups = $derived(group(found.filter((i) => !i.advanced)));
	const advanced = $derived(group(found.filter((i) => i.advanced)));
	let showAdvanced = $state(false);
	$effect(() => {
		if (!open) showAdvanced = !!items.find((i) => i.value === value)?.advanced; // ready for the next time
	});
	let field = $state(null);
	$effect(() => {
		if (open) return () => setTimeout(() => !open && document.activeElement === field && onclose?.());
	});
	const uid = $props.id();
	const toggleId = `${uid}-advanced`;

	// Each item is a component, and hundreds take long to draw: only the rows from start to end are there, more come
	// while one scrolls. A row is a group, LINE or MORE
	const LINE = 'line', MORE = 'more', ROWS = 40;
	const rows = $derived.by(() => {
		const fixed = query ? 0 : groups.filter((g) => g[0].fixed).length;
		const list = fixed && fixed < groups.length ? groups.toSpliced(fixed, 0, LINE) : groups;
		return advanced.length ? [...list, ...(query ? [] : [MORE]), ...(query || showAdvanced ? advanced : [])] : list;
	});
	const place = $derived(new Map([...groups, ...advanced].flat().map((i, n) => [i.value, n + 1]))); // for screen readers
	let start = $state(0), end = $state(ROWS), viewport = $state(null);
	let opened = false;
	$effect.pre(() => {
		query;
		if (open) untrack(() => {
			const chosen = opened ? -1 : rows.findIndex((r) => Array.isArray(r) && r.some((i) => i.value === value));
			start = Math.max(0, chosen - ROWS / 2);
			end = start + ROWS;
		});
		opened = open;
	});
	$effect(() => {
		if (query && viewport) viewport.scrollTop = 0;
	});
	function onscroll() {
		const { scrollTop, clientHeight, scrollHeight } = viewport;
		if (scrollTop + clientHeight > scrollHeight - 200 && end < rows.length) end += ROWS;
		if (scrollTop > 200 || !start) return;
		flushSync(() => (start = Math.max(0, start - ROWS)));
		viewport.scrollTop += viewport.scrollHeight - scrollHeight; // what one sees stays where it is
	}
	// preventDefault: for the combobox the row is an item, and picking one would close the list
	async function toggleAdvanced(e) {
		e.preventDefault();
		showAdvanced = !showAdvanced;
		end = Math.max(end, rows.indexOf(MORE) + ROWS);
		await tick();
		viewport.scrollTop += document.getElementById(toggleId).getBoundingClientRect().top - viewport.getBoundingClientRect().top - 4;
	}
	// an input has one colour: closed, a text with a muted variant lies over it
	const twoPart = $derived(open ? null : items.find((i) => i.value === value && i.variant));

	// typing replaces the shown choice instead of adding to it (after a click: the browser puts the
	// caret only once the event is over)
	const selectAll = (e) => !search && e.target.select();
	// coming back to the browser window focuses the field again: that must not open the list
	let windowLeft = false;

	// the × goes away with the choice: the focus moves on to the chevrons (the text would open the list)
	async function clear(e) {
		const field = e.currentTarget.parentElement;
		onclear();
		await tick();
		field.querySelector('[data-slot=combobox-trigger]')?.focus();
	}
</script>

{#snippet named(i)}
	<span class={i.wraps ? '' : 'truncate'}>{headingOf(i) || i.label}</span>
	{#if i.note}<span class="text-muted-foreground ml-auto text-xs font-normal">{i.note}</span>
	{:else if i.category}<span class="text-muted-foreground ml-auto text-xs font-normal capitalize">{i.category}</span>{/if}
{/snippet}

{#snippet item(i)}
	<Combobox.Item value={i.value} disabled={i.disabled} label={full(i)} aria-label={[full(i), i.category, i.note].filter(Boolean).join(', ')} aria-setsize={place.size} aria-posinset={place.get(i.value)} class={headingOf(i) && 'pl-5'}>
		{#if headingOf(i)}<span class="truncate">{i.row ?? i.variant}</span>{:else}{@render named(i)}{/if}
	</Combobox.Item>
{/snippet}

{#snippet row(group)}
	{#if group === LINE}
		<Separator decorative class="-mx-1 my-1 data-horizontal:w-auto" />
	{:else if group === MORE}
		<Combobox.Item id={toggleId} value={toggleId} label="Advanced" aria-expanded={showAdvanced} class="text-muted-foreground" onpointerup={toggleAdvanced}>
			Advanced <ChevronRightIcon class={showAdvanced ? 'rotate-90' : ''} />
		</Combobox.Item>
	{:else if headingOf(group[0])}
		<Combobox.Group>
			<Combobox.GroupHeading class="flex items-center gap-2 pr-8">{@render named(group[0])}</Combobox.GroupHeading>
			{#each group as i (i.value)}{@render item(i)}{/each}
		</Combobox.Group>
	{:else}
		{@render item(group[0])}
	{/if}
{/snippet}

<Combobox.Root items={items.map((i) => ({ value: i.value, label: full(i), disabled: i.disabled }))} allowDeselect={false} bind:open bind:search bind:value={() => value, (v) => v && onpick(v)}>
	<Combobox.Input
		bind:ref={field}
		class={[className, quiet && quietClass, warning && !open && 'sm:[&_input]:field-sizing-content sm:[&_input]:flex-initial', twoPart && '[&_input]:text-transparent [&_input]:selection:text-transparent']}
		spellcheck="false"
		onfocus={(e) => {
			if (!windowLeft) queueMicrotask(() => (open = true)); // after a click on the chevrons, which would close it again
			selectAll(e);
		}}
		onblur={(e) => (windowLeft = document.activeElement === e.currentTarget)}
		onclick={(e) => setTimeout(selectAll, 0, e)}
		onkeydown={(e) => {
			if (!open) selectAll(e);
			else if (e.key === 'Enter' && e.currentTarget.getAttribute('aria-activedescendant') === toggleId) toggleAdvanced(e);
		}}
		trigger={!onclear}
		{...inputProps}
	>
		{#if twoPart}
			<span aria-hidden="true" class={['pointer-events-none absolute left-2.5 truncate text-base md:text-sm', warning ? 'right-8 sm:right-14' : 'right-8']}>
				{twoPart.label} <span class="text-muted-foreground">· {twoPart.variant}</span>
			</span>
		{/if}
		{#if warning && !open}
			<Tooltip.Root>
				<Tooltip.Trigger class="text-warning ml-1.5 inline-flex shrink-0 max-sm:hidden" aria-label={warning}><TriangleAlertIcon class="size-4" /></Tooltip.Trigger>
				<Tooltip.Content>{warning}</Tooltip.Content>
			</Tooltip.Root>
			<!-- the rest of the field: the text ends at the triangle -->
			<button type="button" tabindex="-1" aria-hidden="true" class="flex-1 cursor-text self-stretch max-sm:hidden" onclick={() => field.focus()}></button>
		{/if}
		{#if onclear}
			<!-- after: bigger than it looks, for a finger -->
			<Button variant="ghost" size="icon-sm" class="text-muted-foreground relative mr-0.5 after:absolute after:-inset-y-2 after:-right-1 after:-left-3" aria-label={clearLabel} onclick={clear}><XIcon /></Button>
		{/if}
	</Combobox.Input>
	<Combobox.Content bind:viewport {onscroll} class="w-72 min-w-(--bits-combobox-anchor-width)">
		{#each rows.slice(start, end) as group (group[0].value ?? group)}{@render row(group)}{/each}
		{#if !found.length}<Combobox.Empty>Nothing found.</Combobox.Empty>{/if}
	</Combobox.Content>
</Combobox.Root>
