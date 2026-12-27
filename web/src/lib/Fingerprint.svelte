<script>
	// The fingerprint of our key for Secure Boot, in two lines of 10 bytes, as the machine shows it.
	import { data } from '#lib/store.svelte.js';
</script>

<span class="font-mono text-xs whitespace-pre-line">{data.secureBootKey.slice(0, 29)}{'\n'}{data.secureBootKey.slice(30)}</span>
