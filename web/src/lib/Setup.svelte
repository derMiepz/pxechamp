<script>
	import { api } from '#lib/api.js';
	import { data, load } from '#lib/store.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import Logo from '#lib/Logo.svelte';

	// First start: no admin password yet. The server logged a setup code, so only someone who can
	// read its log sets the password.
	let { children } = $props(); // above the card
	let code = $state('');
	let password = $state('');
	let again = $state('');
	let error = $state('');
	let busy = $state(false);

	async function submit(e) {
		e.preventDefault();
		if (!code) error = 'Enter the setup code from the server log';
		else if (!password) error = 'Enter a password';
		else if (password !== again) error = 'The passwords differ';
		if (error) return;
		busy = true;
		try {
			await api.post('/setup', { code, password });
			data.auth = null;
			await load();
		} catch (err) {
			error = err.message;
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Set up · PXEChamp</title></svelte:head>

<div class="flex min-h-[calc(100dvh-3rem)] flex-col items-center justify-center gap-6">
	{@render children?.()}
	<Card.Root class="w-full max-w-sm">
		<Card.Header class="items-center">
			<Card.Title class="flex items-center gap-3 text-xl"><Logo /> PXEChamp</Card.Title>
			<Card.Description>The setup code is in the server log.</Card.Description>
		</Card.Header>
		<Card.Content>
			<form novalidate onsubmit={submit} oninput={() => (error = '')} class="grid gap-4">
				<input type="text" name="username" autocomplete="username" value="admin" hidden />
				<Field.Field class="gap-2">
					<Field.Label for="code">Setup code</Field.Label>
					<Input id="code" autocomplete="off" inputmode="numeric" placeholder="1234-5678" bind:value={code} autofocus />
				</Field.Field>
				<Field.Field class="gap-2">
					<Field.Label for="password">New password</Field.Label>
					<Input id="password" type="password" revealable autocomplete="new-password" bind:value={password} />
				</Field.Field>
				<Field.Field class="gap-2">
					<Field.Label for="again">New password again</Field.Label>
					<Input id="again" type="password" revealable autocomplete="new-password" bind:value={again} />
					{#if error}<p class="text-destructive text-sm">{error}</p>{/if}
				</Field.Field>
				<Button type="submit" loading={busy}>Set password</Button>
			</form>
		</Card.Content>
	</Card.Root>
</div>
