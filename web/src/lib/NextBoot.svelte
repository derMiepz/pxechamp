<script module>
	const MENU = ' menu'; // no id has a space
	// what can boot, made once for all rows
	const targets = $derived.by(() => {
		const images = data.entries.filter((e) => e.enabled && (!e.downloads || e.version));
		const items = (e, choices, advanced) =>
			choices.map((v) => ({ value: v.id, label: e.name, variant: v.label, category: e.category, tags: [...(e.tags ?? []), e.id], arch: e.arch, advanced }));
		// nobody can turn these off: they come first and look alike, the search still knows the category
		const fixed = (e) => e.always && e.category !== 'tools';
		return [
			{ value: MENU, label: 'Boot menu', fixed: true },
			...images.filter(fixed).flatMap((e) => items({ ...e, category: '', tags: [...(e.tags ?? []), e.category] }, e.variants ?? [{ id: e.id }]).map((i) => ({ ...i, fixed: true }))),
			...images.filter((e) => !fixed(e)).flatMap((e) => items(e, e.variants ?? [{ id: e.id }])),
			...images.flatMap((e) => items(e, e.advanced ?? [], true))
		];
	});
</script>

<script>
	// What a client boots next time, once: the field of the clients table and of the client's page.
	import { data, run, setNextBoot } from '#lib/store.svelte.js';
	import { clientName, nextProblem } from '#lib/format.js';
	import NextBootToast from '#lib/NextBootToast.svelte';
	import SearchSelect from '#lib/SearchSelect.svelte';

	// quiet: with a mouse no box until it is used, and a triangle for its problem, for the table. onclose: see SearchSelect.svelte
	let { c, quiet = false, onclose } = $props();
	const label = $derived(`${clientName(c)} (${c.mac})`); // tells which machine it is

	// what the menu of this machine lists, and its next boot, should that not be there now
	const items = $derived.by(() => {
		const list = targets.filter((t) => !c.arch || !t.arch?.length || t.arch.includes(c.arch));
		if (c.next && !list.some((t) => t.value === c.next.id)) {
			const { id: value, label, variant } = c.next;
			const e = data.entries.find((e) => e.id === value.split('/')[0]) ?? {};
			const last = variant ? list.findLastIndex((t) => t.variant && t.label === label) : -1; // below its heading
			list.splice(last < 0 ? list.length : last + 1, 0, { value, label, variant, category: e.category, tags: [...(e.tags ?? []), e.id], advanced: list[last]?.advanced });
		}
		return list;
	});
	function setNext(id) {
		if (id === (c.next?.id ?? MENU)) return;
		const { label: image, variant } = items.find((t) => t.value === id);
		const next = id === MENU ? null : { id, label: image, variant };
		run(() => setNextBoot(c.mac, next), NextBootToast, { componentProps: { machine: label, image, variant } });
	}
</script>

<SearchSelect
	{items}
	{onclose}
	value={c.next?.id ?? MENU}
	onpick={setNext}
	onclear={c.next && (() => setNext(MENU))}
	clearLabel="Take back the next boot of {label}"
	{quiet}
	warning={quiet ? nextProblem(c) : ''}
	class={[quiet && 'phone:h-11', !c.next && 'has-[input[aria-expanded=false]]:text-muted-foreground']}
	aria-label="Next boot of {label}"
/>
