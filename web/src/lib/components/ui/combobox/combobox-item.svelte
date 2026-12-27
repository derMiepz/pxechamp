<script>
	import { Combobox as ComboboxPrimitive } from 'bits-ui';
	import CheckIcon from '@lucide/svelte/icons/check';
	import { cn } from '#lib/utils.js';

	let { class: className, children: content, ...restProps } = $props();
</script>

<ComboboxPrimitive.Item
	data-slot="combobox-item"
	class={cn(
		'data-highlighted:bg-accent data-highlighted:text-accent-foreground relative flex w-full cursor-default items-center gap-2 rounded-md py-1 pr-8 pl-1.5 text-sm outline-hidden select-none data-disabled:pointer-events-none data-disabled:opacity-50 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*=size-])]:size-4',
		className
	)}
	{...restProps}
>
	{#snippet children({ selected })}
		{@render content?.()}
		{#if selected}
			<span class="pointer-events-none absolute right-2 flex size-4 items-center justify-center"><CheckIcon /></span>
		{/if}
	{/snippet}
</ComboboxPrimitive.Item>
