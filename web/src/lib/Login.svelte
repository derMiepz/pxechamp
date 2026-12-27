<script>
	import { api } from '#lib/api.js';
	import { data, load } from '#lib/store.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import Logo from '#lib/Logo.svelte';

	// Shown by the layout instead of the pages while a login is needed.
	let { children } = $props(); // above the card
	let password = $state('');
	let error = $state('');
	let busy = $state(false);

	async function submit(e) {
		e.preventDefault();
		if (!password) {
			error = 'Enter the password';
			return;
		}
		busy = true;
		try {
			await api.post('/login', { password });
			data.auth = null; // checked again by load()
			await load();
		} catch (err) {
			error = err.message;
			requestAnimationFrame(() => document.getElementById('password')?.select());
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Log in · PXEChamp</title></svelte:head>

<div class="flex min-h-[calc(100dvh-3rem)] flex-col items-center justify-center gap-6">
	{@render children?.()}
	<Card.Root class="w-full max-w-sm">
		<Card.Header class="items-center">
			<Card.Title class="flex items-center gap-3 text-xl"><Logo /> PXEChamp</Card.Title>
		</Card.Header>
		<Card.Content>
			<form novalidate onsubmit={submit} oninput={() => (error = '')} class="grid gap-4">
				<!-- hidden user name, so password managers know which login this is -->
				<input type="text" name="username" autocomplete="username" value="admin" hidden />
				<Field.Field class="gap-2">
					<Field.Label for="password">Admin password</Field.Label>
					<Input
						id="password"
						name="password"
						type="password"
						revealable
						autocomplete="current-password"
						bind:value={password}
						aria-invalid={!!error}
						autofocus
					/>
					{#if error}<p class="text-destructive text-sm">{error}</p>{/if}
				</Field.Field>
				<Button type="submit" loading={busy}>Log in</Button>
			</form>
		</Card.Content>
	</Card.Root>
</div>
