<script>
	// Behind the name of an image that is not built in. e: an entry as /api/v1/images has it.
	import { Badge } from '#lib/components/ui/badge/index.js';

	let { e } = $props();
</script>

{#if e.own}<Badge variant="secondary" class="align-middle">{e.own === 'iso' ? 'ISO' : 'Plugin'}</Badge>{/if}
