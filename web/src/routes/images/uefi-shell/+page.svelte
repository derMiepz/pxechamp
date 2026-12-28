<script>
	// The UEFI Shell: the files that it gets, from custom/uefi-shell in the data directory.
	import { data } from '#lib/store.svelte.js';
	import { shell } from '#lib/toolfiles.svelte.js';
	import BackLink from '#lib/BackLink.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import ToolFiles from '#lib/ToolFiles.svelte';

	const program = $derived(shell.files?.find((f) => !f.problem && /\.efi$/i.test(f.name))?.name ?? 'NAME.efi');
</script>

<svelte:head><title>UEFI Shell · PXEChamp</title></svelte:head>

{#if data.loaded}<BackLink href="/images">Images</BackLink>{/if}
<ToolFiles tool={shell} description="Secure Boot has to be off." empty="Drop files here, like a BIOS update and its flash tool.">
	{#snippet title()}<EntryIcon e={{ id: 'uefi-shell' }} class="text-muted-foreground size-6 shrink-0" /> UEFI Shell{/snippet}
	In the shell, type <code class="text-foreground font-mono">fs0:</code> and Enter, then <code class="text-foreground font-mono break-words">{program}</code>. Wrong drive? <code class="text-foreground font-mono">map -r</code> lists them, yours has <code class="text-foreground font-mono">http://</code> in it.
</ToolFiles>
