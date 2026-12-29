<script>
	// Windows 11 on a PC that Microsoft does not support: a card of the page Windows.
	import { api } from '#lib/api.js';
	import { data, run } from '#lib/store.svelte.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';

	let busy = $state(false);
	async function set(on) {
		busy = true;
		await run(() => api.put('/settings', { ...data.settings, windows_no_tpm: on }));
		busy = false;
	}
</script>

<Card.Root>
	<Card.Header>
		<Card.Title id="no-tpm">Windows 11 without TPM 2.0</Card.Title>
		<Card.Description>
			Windows Setup leaves out its checks for TPM, processor and Secure Boot. Microsoft does not support such a PC, and it may not get all updates.
		</Card.Description>
		<Card.Action><Switch aria-labelledby="no-tpm" disabled={busy} bind:checked={() => data.settings.windows_no_tpm, set} /></Card.Action>
	</Card.Header>
</Card.Root>
