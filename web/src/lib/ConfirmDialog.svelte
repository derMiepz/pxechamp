<script>
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	// Asks before something is deleted, or ends. A dialog of its own, not in place of the button: its confirm
	// button is somewhere else, so a double click can't confirm.
	// variant: of the confirm button. onconfirm: async; the dialog stays open with a spinner until it's done, then closes.
	// The spinner goes on until the dialog has faded out
	let { open = $bindable(false), title, confirm = 'Delete', keep = 'Keep', variant = 'destructive', Icon = TrashIcon, onconfirm, onCloseAutoFocus, children } = $props();
	let busy = $state(false);

	async function run() {
		busy = true;
		try {
			await onconfirm();
		} catch (e) {
			busy = false;
			throw e;
		}
		open = false;
	}
</script>

<!-- no closing while it runs: the result would come in after it's gone -->
<Dialog.Root bind:open={() => open, (v) => !busy && (open = v)} onOpenChangeComplete={(open) => open || (busy = false)}>
	<Dialog.Content class="sm:max-w-md" showCloseButton={false} {onCloseAutoFocus}>
		<Dialog.Header>
			<Dialog.Title>{title}</Dialog.Title>
			{#if children}<Dialog.Description>{@render children()}</Dialog.Description>{/if}
		</Dialog.Header>
		<Dialog.Footer>
			<Button variant="outline" disabled={busy} onclick={() => (open = false)}>{keep}</Button>
			<Button {variant} loading={busy} onclick={run}><Icon /> {confirm}</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>