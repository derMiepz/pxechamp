<script>
	import { Combobox as ComboboxPrimitive } from 'bits-ui';
	import { cn } from '#lib/utils.js';

	let { class: className, ...restProps } = $props();
</script>

<ComboboxPrimitive.Group data-slot="combobox-group" class={cn('scroll-my-1', className)} {...restProps} />
