<script>
	// An image on a page that is about more than it (Hardware, FreeDOS): Add, then how it is and the way to its own page.
	import { addImage } from '#lib/store.svelte.js';
	import { bytes } from '#lib/format.js';
	import { isBusy, progressText } from '#lib/image.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import PlusIcon from '@lucide/svelte/icons/plus';

	let { e, class: extra } = $props();
</script>

{#snippet link(text, color = '')}
	<a href="/images/{e.id}" aria-label="{e.name}: {text}" class="{color} phone:py-2 inline-block underline underline-offset-4">{text}</a>
{/snippet}

{#if !e.enabled}
	<div class={['flex flex-wrap items-center gap-x-3 gap-y-2 text-sm', extra]}>
		<Button variant="outline" class="max-sm:h-11" onclick={() => addImage(e)}><PlusIcon /> Add {e.name}</Button>
		<span class="text-muted-foreground">Not in the boot menu yet{e.download_size ? ` · ${bytes(e.download_size)} download` : ''}</span>
	</div>
{:else}
	<p class={['text-muted-foreground text-sm', extra]}>
		{#if isBusy(e)}{progressText(e)}
		{:else if !e.version && e.status === 'failed'}{@render link('Download failed', 'text-destructive')}
		{:else}{e.version ? 'In the boot menu' : 'Not downloaded'} · {@render link('Details')}{/if}
	</p>
{/if}
