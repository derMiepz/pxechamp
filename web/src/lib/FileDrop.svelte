<script>
	// Files dropped anywhere on the page. text: what stands over it meanwhile
	// onfiles(files, entries): entries as the browser has them for folders
	let { text, onfiles } = $props();
	let over = $state(0); // the leave of one element comes after the enter of the next
	const hasFiles = (ev) => ev.dataTransfer?.types.includes('Files');
	function drop(ev) {
		if (!hasFiles(ev)) return;
		ev.preventDefault();
		over = 0;
		onfiles([...ev.dataTransfer.files], [...ev.dataTransfer.items].map((i) => i.webkitGetAsEntry()));
	}
</script>

<svelte:window
	ondragenter={(ev) => hasFiles(ev) && over++}
	ondragleave={(ev) => hasFiles(ev) && (over = Math.max(0, over - 1))}
	ondragover={(ev) => hasFiles(ev) && ev.preventDefault()}
	ondrop={drop}
/>

{#if over}
	<div class="bg-background/80 pointer-events-none fixed inset-0 z-[60] flex items-center justify-center p-6">
		<p class="border-primary rounded-xl border-2 border-dashed px-10 py-16 text-center text-lg font-medium">{text}</p>
	</div>
{/if}
