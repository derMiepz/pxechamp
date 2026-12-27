<script>
	import { cn } from '#lib/utils.js';

	let { class: className, children, ...restProps } = $props();
</script>

<div
	data-slot="combobox-empty"
	class={cn('text-muted-foreground flex w-full justify-center py-2 text-center text-sm', className)}
	{...restProps}
>
	{@render children?.()}
</div>
