<script>
	// The answers for every Quick install, saved once. The password never comes back from the server.
	import { api } from '#lib/api.js';
	import { focusError, plain, submit } from '#lib/form.js';
	import { keymapItems } from '#lib/keymaps.js';
	import SearchSelect from '#lib/SearchSelect.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { toast } from 'svelte-sonner';

	// saved: GET /install/defaults, reload gets it anew. What is typed here stays until Save or Discard
	let { saved, reload } = $props();
	const fresh = () => ({ user: saved.user, keymap: saved.keymap, timezone: saved.timezone, password: '', forget: false });
	let form = $state(fresh());
	let errors = $state({});
	let refused = $state(false);
	let busy = $state(false);
	let element = $state(null);
	const dirty = $derived(JSON.stringify(form) !== JSON.stringify(fresh()));
	const hasPassword = $derived(saved.saved && !form.forget);

	function discard() {
		form = fresh();
		errors = {};
		refused = false;
	}
	async function save(ev) {
		ev.preventDefault();
		busy = true;
		const result = await submit(() => api.put('/install/defaults', form));
		busy = false;
		errors = result ?? {};
		refused = !!result;
		if (refused) return focusError(element);
		toast.success('Saved');
		await reload();
		discard();
	}
</script>

<Card.Root>
	<Card.Header>
		<Card.Title>Defaults</Card.Title>
		<Card.Description>Filled in for every installation.</Card.Description>
	</Card.Header>
	<Card.Content>
		<form novalidate onsubmit={save} bind:this={element}>
			<Field.Group>
				<Field.Field data-invalid={!!errors.user}>
					<Field.Label for="d-user">User</Field.Label>
					<Input id="d-user" bind:value={form.user} oninput={() => delete errors.user} placeholder="Named after the system" aria-invalid={!!errors.user} {...plain} />
					{#if errors.user}<Field.Error>{errors.user}</Field.Error>{/if}
				</Field.Field>
				<Field.Field data-invalid={!!errors.password}>
					<Field.Label for="d-password">Password</Field.Label>
					<div class="flex gap-2">
						<div class="min-w-0 flex-1">
							<Input
								id="d-password"
								type="password"
								revealable
								bind:value={form.password}
								oninput={() => delete errors.password}
								placeholder={hasPassword ? 'Saved, type to change it' : 'Random each time'}
								autocomplete="off"
								savable={false}
								aria-invalid={!!errors.password}
							/>
						</div>
						{#if hasPassword}<Button variant="outline" onclick={() => (form.forget = true)}>Delete</Button>{/if}
					</div>
					{#if errors.password}<Field.Error>{errors.password}</Field.Error>{/if}
					<Field.Description>Take a long password or none: its hash is sent unencrypted.</Field.Description>
				</Field.Field>
				<Field.Field data-invalid={!!errors.keymap}>
					<Field.Title>Keyboard</Field.Title>
					<SearchSelect items={keymapItems()} value={form.keymap || 'us'} onpick={(k) => (form.keymap = k)} aria-label="Keyboard" aria-invalid={!!errors.keymap} />
					{#if errors.keymap}<Field.Error>{errors.keymap}</Field.Error>{/if}
				</Field.Field>
				<Field.Field data-invalid={!!errors.timezone}>
					<Field.Title>Time zone</Field.Title>
					<SearchSelect
						items={saved.zones.map((z) => ({ value: z, label: z }))}
						value={form.timezone}
						onpick={(z) => (form.timezone = z)}
						onclear={form.timezone ? () => (form.timezone = '') : undefined}
						clearLabel="Take that of the browser"
						placeholder="That of the browser"
						aria-label="Time zone"
						aria-invalid={!!errors.timezone}
					/>
					{#if errors.timezone}<Field.Error>{errors.timezone}</Field.Error>{/if}
				</Field.Field>
				<div class="flex flex-wrap items-center gap-2">
					<Button type="submit" variant="outline" loading={busy} disabled={!dirty}>Save</Button>
					{#if dirty}<Button variant="ghost" onclick={discard}>Discard changes</Button>{/if}
					{#if refused}<p class="text-destructive text-sm">Nothing was saved.</p>{/if}
				</div>
			</Field.Group>
		</form>
	</Card.Content>
</Card.Root>
