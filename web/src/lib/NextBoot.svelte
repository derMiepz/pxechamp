<script module>
	import { data, run, setNextBoot } from '#lib/store.svelte.js';
	import { clientName, nextProblem } from '#lib/format.js';
	import NextBootToast from '#lib/NextBootToast.svelte';

	export const MENU = ' menu'; // no id has a space
	// what can boot, made once for all rows
	const targets = $derived.by(() => {
		const images = data.entries.filter((e) => e.enabled && (!e.downloads || e.version) && (!e.systems?.length || e.systems.some((s) => s.picked && s.installed_at)));
		const items = (e, choices, advanced) =>
			choices.map((v) => ({ value: v.id, label: e.name, variant: v.label, category: e.category, tags: [...(e.tags ?? []), e.id], arch: e.arch, advanced }));
		// nobody can turn these off: they come first and look alike, the search still knows the category
		const fixed = (e) => e.always && e.category !== 'tools';
		const list = [
			{ value: MENU, label: 'Boot menu', fixed: true },
			...images.filter(fixed).flatMap((e) => items({ ...e, category: '', tags: [...(e.tags ?? []), e.category] }, e.variants ?? [{ id: e.id }]).map((i) => ({ ...i, fixed: true }))),
			...images.filter((e) => !fixed(e)).flatMap((e) => items(e, e.variants ?? [{ id: e.id }])),
			...images.flatMap((e) => items(e, e.advanced ?? [], true))
		];
		// the scan and the tests below one heading, as in the boot menu (menu.go)
		const scan = list.find((t) => t.value === 'hwinfo'), tests = list.filter((t) => t.value.startsWith('hwtest/'));
		if (!scan || !tests.length) return list;
		const hardware = [scan, ...tests].map((t) => ({ ...t, heading: 'Hardware', row: t === scan ? 'Scan' : `Test ${t.variant}` }));
		return list.flatMap((t) => (t === scan ? hardware : tests.includes(t) ? [] : t));
	});

	const labelOf = (c) => `${clientName(c)} (${c.mac})`; // tells which machine it is
	// what the menu of this machine lists, and its next boot, should that not be there now
	const starts = (c, t) => !c.arch || !t.arch?.length || t.arch.includes(c.arch);
	export function choices(c) {
		const list = targets.filter((t) => starts(c, t));
		if (c.next && !list.some((t) => t.value === c.next.id)) {
			const { id: value, label, variant } = c.next;
			const e = data.entries.find((e) => e.id === value.split('/')[0]) ?? {};
			const last = variant ? list.findLastIndex((t) => t.variant && t.label === label) : -1; // below its heading
			list.splice(last < 0 ? list.length : last + 1, 0, { value, label, variant, category: e.category, tags: [...(e.tags ?? []), e.id], advanced: list[last]?.advanced });
		}
		return list;
	}
	export const chosen = (c) => c.next?.id ?? MENU;
	// what several can start, who: those of them that can
	export const choicesOfAll = (machines) =>
		targets.map((t) => ({ ...t, who: machines.filter((c) => starts(c, t)) })).filter((t) => t.who.length)
			.map((t) => (t.who.length < machines.length ? { ...t, note: `${t.who.length} of ${machines.length}` } : t));
	export const save = (c, { value: id, label, variant }) => setNextBoot(c.mac, id === MENU ? null : { id, label, variant });
	// for the message that list got id: the button that gives each what it had. Not one that has booted since or got
	// something else, and never a zero touch plan: what erases a disk is only ever asked for in its own dialog
	export function undo(list, id) {
		const had = list.map((c) => ({ mac: c.mac, next: c.plan ? null : c.next }));
		const onClick = () => {
			const still = had.filter(({ mac }) => data.clients.some((c) => c.mac === mac && chosen(c) === id));
			const text = !still.length ? 'Too late to undo' : still.length < had.length ? `Undone for ${still.length} of ${had.length} machines` : ''; // one sees it
			run(() => Promise.all(still.map(({ mac, next }) => setNextBoot(mac, next))), text);
		};
		return { action: { label: 'Undo', onClick }, duration: 8000 };
	}
	export function setNext(c, id) {
		if (id === chosen(c)) return;
		const t = choices(c).find((t) => t.value === id), { label: image, variant } = t;
		run(() => save(c, t), NextBootToast, { componentProps: { machine: labelOf(c), image, variant }, ...undo([c], id) });
	}
</script>

<script>
	// What a client boots next time, once: the field of the clients table and of the client's page.
	import SearchSelect from '#lib/SearchSelect.svelte';

	// quiet: with a mouse no box until it is used, and a triangle for its problem, for the table. onclose: see SearchSelect.svelte
	let { c, quiet = false, onclose } = $props();
	const label = $derived(labelOf(c));
	const items = $derived(choices(c));
</script>

<SearchSelect
	{items}
	{onclose}
	value={chosen(c)}
	onpick={(id) => setNext(c, id)}
	onclear={c.next && (() => setNext(c, MENU))}
	clearLabel="Take back the next boot of {label}"
	{quiet}
	warning={quiet ? nextProblem(c) : ''}
	class={[quiet && 'phone:h-11', !c.next && 'has-[input[aria-expanded=false]]:text-muted-foreground']}
	aria-label="Next boot of {label}"
/>
