<!--
	Combobox like in dokploy-ext: you type straight into the field, the list below filters.
	Filtering is up to the caller: bind:search and render only the matching items.
-->
<script>
	import { Combobox as ComboboxPrimitive } from 'bits-ui';
	import { setComboboxContext } from './ctx.js';

	let {
		value = $bindable(),
		open = $bindable(false),
		search = $bindable(''),
		type = 'single',
		items = [],
		onOpenChangeComplete,
		children,
		...restProps
	} = $props();

	const ctx = $state({
		anchor: null,
		input: null,
		open: () => (open = true),
		search: (v) => (search = v)
	});
	setComboboxContext(ctx);

	// the input shows the selected item's label while closed (single mode): drops
	// half-typed search text on close, and follows value changes from outside
	const showSelected = () => {
		if (ctx.input && type === 'single') ctx.input.value = items.find((i) => i.value === value)?.label ?? '';
	};
	$effect(() => {
		if (!open) showSelected();
	});
</script>

<ComboboxPrimitive.Root
	{type}
	{items}
	bind:value
	bind:open
	onOpenChangeComplete={(o) => {
		if (!o) {
			search = '';
			showSelected();
		}
		onOpenChangeComplete?.(o);
	}}
	{...restProps}
>
	{@render children?.()}
</ComboboxPrimitive.Root>
