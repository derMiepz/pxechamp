<script>
	// A file on its way to the server, in an Item.Group. u: see uploads.svelte.js, waiting: others come first
	import { bytes } from '#lib/format.js';
	import { speedText } from '#lib/speed.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Progress } from '#lib/components/ui/progress/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import XIcon from '@lucide/svelte/icons/x';

	let { u, waiting, Icon, oncancel } = $props();
	const percent = $derived(Math.floor((100 * u.done) / u.size));
</script>

<Item.Root role="listitem" class="relative flex-nowrap rounded-none px-0 not-last:border-b-border">
	<Icon class="text-muted-foreground size-5 shrink-0" />
	<Item.Content class="min-w-0">
		<Item.Title class="w-full"><span class="truncate">{u.name}</span></Item.Title>
		<Item.Description class="text-xs tabular-nums">{waiting ? 'Waiting' : `Uploading ${percent} % of ${bytes(u.size)}${speedText(`upload ${u.name}`)}`}</Item.Description>
	</Item.Content>
	<Button variant="ghost" size="icon" class="max-sm:size-11" title="Cancel" aria-label="Cancel {u.name}" onclick={() => oncancel(u.name)}><XIcon /></Button>
	{#if !waiting}<Progress value={percent} class="absolute inset-x-0 -bottom-px h-0.5 w-auto rounded-none" aria-label="{u.name}: upload" />{/if}
</Item.Root>
