<script>
	import { Combobox as ComboboxPrimitive } from 'bits-ui';
	import { cn } from '#lib/utils.js';
	import { getComboboxContext } from './ctx.js';

	// viewport, onscroll: of what scrolls, for a list that draws only what is seen
	let { class: className, sideOffset = 6, align = 'start', viewport = $bindable(null), onscroll, children, ...restProps } = $props();
	const ctx = getComboboxContext();
</script>

<ComboboxPrimitive.Portal>
	<ComboboxPrimitive.Content
		data-slot="combobox-content"
		customAnchor={ctx.anchor}
		{sideOffset}
		{align}
		collisionPadding={8}
		class={cn(
			'bg-popover text-popover-foreground ring-foreground/10 data-open:animate-in data-open:fade-in-0 data-open:zoom-in-95 data-[side=bottom]:slide-in-from-top-2 data-[side=top]:slide-in-from-bottom-2 z-50 w-(--bits-combobox-anchor-width) rounded-lg shadow-md ring-1 duration-100',
			className
		)}
		{...restProps}
	>
		<!-- what scrolls: bits-ui keeps the highlighted item in view only in here -->
		<ComboboxPrimitive.Viewport bind:ref={viewport} {onscroll} data-slot="combobox-viewport" class="max-h-72 overscroll-contain p-1 [overflow-anchor:none]">
			{@render children?.()}
		</ComboboxPrimitive.Viewport>
	</ComboboxPrimitive.Content>
</ComboboxPrimitive.Portal>
