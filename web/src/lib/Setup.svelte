<script>
	import { api } from '#lib/api.js';
	import { data, load } from '#lib/store.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import Logo from '#lib/Logo.svelte';
	import { copy } from '#lib/copy.js';
	import CheckIcon from '@lucide/svelte/icons/check';
	import CopyIcon from '@lucide/svelte/icons/copy';

	// First start: no admin password yet. The server logged a link with a setup code, so only someone
	// who can read its log sets the password. link: the code of that link, '' = opened without it.
	let { link, children } = $props(); // children: above the card
	const commands = ['docker logs pxechamp', 'sudo journalctl -u pxechamp'];
	let copied = $state('');
	let code = $state(link);
	let ask = $state(!link);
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
			if (err.status === 403) ask = true; // wrong code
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
			{#if ask}<Card.Description>Open the link from the server log, or enter its code here.</Card.Description>{/if}
		</Card.Header>
		<Card.Content class="grid gap-4">
			{#if ask}
				<div class="grid gap-2">
					{#each commands as c (c)}
						<div class="flex gap-2">
							<Input readonly value={c} aria-label="Command" class="phone:h-11 font-mono text-xs" onfocus={(ev) => ev.target.select()} />
							<Button variant="outline" size="icon" class="phone:size-11" title="Copy" aria-label="Copy {c}" onclick={() => (copied = copy(c) ? c : '')}>
								{#if copied === c}<CheckIcon />{:else}<CopyIcon />{/if}
							</Button>
						</div>
					{/each}
				</div>
			{/if}
			<form novalidate onsubmit={submit} oninput={() => (error = '')} class="grid gap-4">
				<input type="text" name="username" autocomplete="username" value="admin" hidden />
				{#if ask}
					<Field.Field class="gap-2">
						<Field.Label for="code">Setup code</Field.Label>
						<Input id="code" autocomplete="off" inputmode="numeric" placeholder="1234-5678" bind:value={code} autofocus />
					</Field.Field>
				{/if}
				<Field.Field class="gap-2">
					<Field.Label for="password">New password</Field.Label>
					<Input id="password" type="password" revealable autocomplete="new-password" bind:value={password} autofocus={!ask} />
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
