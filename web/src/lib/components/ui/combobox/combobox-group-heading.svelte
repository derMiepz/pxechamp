<script>
	import { Combobox as ComboboxPrimitive } from 'bits-ui';
	import { cn } from '#lib/utils.js';

	let { class: className, ...restProps } = $props();
</script>

<ComboboxPrimitive.GroupHeading
	data-slot="combobox-group-heading"
	class={cn('text-muted-foreground px-1.5 py-1 text-xs', className)}
	{...restProps}
/>
