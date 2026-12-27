<!-- input group: the text input plus a button with chevrons; the popup is anchored to the whole group -->
<script>
	import { Combobox as ComboboxPrimitive } from 'bits-ui';
	import ChevronsUpDownIcon from '@lucide/svelte/icons/chevrons-up-down';
	import { cn } from '#lib/utils.js';
	import { getComboboxContext } from './ctx.js';

	// trigger: false leaves the chevrons out, for a button of its own in their place
	// ref: the text input
	let { ref = $bindable(null), class: className, oninput, onclick, trigger = true, children, ...restProps } = $props();
	const ctx = getComboboxContext();
	$effect(() => {
		ref = ctx.input;
	});
</script>

<div
	bind:this={ctx.anchor}
	data-slot="combobox-input-group"
	class={cn(
		'border-input dark:bg-input/30 has-[input:focus-visible]:border-ring has-[input:focus-visible]:ring-ring/50 has-[input[aria-invalid=true]]:border-destructive has-[input:disabled]:bg-input/50 dark:has-[input:disabled]:bg-input/80 relative flex h-8 w-full min-w-0 items-center rounded-lg border transition-colors has-[input:disabled]:opacity-50 has-[input:focus-visible]:ring-3',
		className
	)}
>
	<ComboboxPrimitive.Input
		data-slot="combobox-input"
		bind:ref={ctx.input}
		class="placeholder:text-muted-foreground h-full min-w-0 flex-1 text-ellipsis bg-transparent py-1 pl-2.5 text-base outline-none disabled:cursor-not-allowed md:text-sm"
		autocomplete="off"
		oninput={(e) => {
			ctx.search(e.currentTarget.value);
			oninput?.(e);
		}}
		onclick={(e) => {
			ctx.open();
			onclick?.(e);
		}}
		{...restProps}
	/>
	{@render children?.()}
	{#if trigger}
		<ComboboxPrimitive.Trigger
			data-slot="combobox-trigger"
			class="text-muted-foreground hover:text-foreground mr-1 flex size-6 shrink-0 items-center justify-center rounded-[calc(var(--radius)-3px)] disabled:pointer-events-none [&_svg]:size-4"
			aria-label="Show options"
		>
			<ChevronsUpDownIcon class="pointer-events-none" />
		</ComboboxPrimitive.Trigger>
	{/if}
</div>
