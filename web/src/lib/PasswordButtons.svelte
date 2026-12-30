<script>
	// Beside a password that is hidden: shows it, and copies it also while it is hidden.
	import { toast } from 'svelte-sonner';
	import { copy } from '#lib/copy.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import CopyIcon from '@lucide/svelte/icons/copy';
	import EyeIcon from '@lucide/svelte/icons/eye';
	import EyeOffIcon from '@lucide/svelte/icons/eye-off';

	let { value, shown = $bindable(false) } = $props();
	const Eye = $derived(shown ? EyeOffIcon : EyeIcon);
	const label = $derived(shown ? 'Hide the password' : 'Show the password');
</script>

<Button variant="ghost" size="icon-sm" class="phone:size-11 touch-manipulation" aria-label={label} title={label} onclick={() => (shown = !shown)}><Eye /></Button>
<Button variant="ghost" size="icon-sm" class="phone:size-11 touch-manipulation" aria-label="Copy the password" title="Copy the password" onclick={() => (copy(value) ? toast.success('Copied') : toast.error('The browser did not copy it'))}><CopyIcon /></Button>
