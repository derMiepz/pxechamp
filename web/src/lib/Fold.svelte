<script>
	// A row that folds what is below it, all of it is the button.
	// onchange(open): somebody clicked. titleClass, triggerClass: how the row looks where it stands
	import * as Collapsible from '#lib/components/ui/collapsible/index.js';
	import { cn } from '#lib/utils.js';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';

	let { id, title, description, open, onchange, class: className, triggerClass, titleClass, children } = $props();
</script>

<Collapsible.Root bind:open={() => open, onchange} class={className}>
	<Collapsible.Trigger {id} class={cn('focus-visible:ring-ring/50 flex w-full cursor-pointer items-start justify-between gap-3 rounded-md text-left outline-none select-none focus-visible:ring-3', triggerClass)}>
		<span class="grid min-w-0 gap-1">
			<span class={cn('text-base leading-snug font-medium', titleClass)}>{title}</span>
			<span class="text-muted-foreground text-sm">{description}</span>
		</span>
		<span class="grid size-7 shrink-0 place-items-center"><ChevronDownIcon class="size-4 transition-transform {open ? 'rotate-180' : ''}" /></span>
	</Collapsible.Trigger>
	<Collapsible.Content>{@render children()}</Collapsible.Content>
</Collapsible.Root>
