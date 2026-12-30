<script>
	// The answers for every Windows Unattended, saved once.
	import { api } from '#lib/api.js';
	import { focusError, plain, submit } from '#lib/form.js';
	import { guessKeymap, keymapItems, windowsKeymaps } from '#lib/keymaps.js';
	import SearchSelect from '#lib/SearchSelect.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { toast } from 'svelte-sonner';

	// saved: windows of GET /install/defaults, zones: its time zones, reload gets it anew
	let { saved = { user: '', keymap: '', timezone: '' }, zones, reload } = $props();
	const fresh = () => ({ user: saved.user, keymap: saved.keymap, timezone: saved.timezone });
	let form = $state(fresh());
	let errors = $state({});
	let busy = $state(false);
	let element = $state(null);
	const dirty = $derived(JSON.stringify(form) !== JSON.stringify(fresh()));

	function discard() {
		form = fresh();
		errors = {};
	}
	async function save(ev) {
		ev.preventDefault();
		busy = true;
		const refused = await submit(() => api.put('/install/windows-defaults', form));
		busy = false;
		errors = refused ?? {};
		if (refused) return focusError(element);
		toast.success('Saved');
		await reload();
		discard();
	}
</script>

<Card.Root>
	<Card.Header>
		<Card.Title>Defaults</Card.Title>
		<Card.Description>Filled in for every Windows. You set the password on the page of each machine.</Card.Description>
	</Card.Header>
	<form class="contents" novalidate onsubmit={save} bind:this={element}>
		<Card.Content>
			<Field.Group>
				<Field.Field data-invalid={!!errors.user}>
					<Field.Label for="w-user">User</Field.Label>
					<Input id="w-user" bind:value={form.user} oninput={() => delete errors.user} placeholder="user" aria-invalid={!!errors.user} {...plain} />
					{#if errors.user}<Field.Error>{errors.user}</Field.Error>{/if}
					<Field.Description>On Windows Server it is always Administrator.</Field.Description>
				</Field.Field>
				<Field.Field data-invalid={!!errors.keymap}>
					<Field.Title>Keyboard layout</Field.Title>
					<SearchSelect items={keymapItems(windowsKeymaps)} value={form.keymap || guessKeymap()} onpick={(k) => (form.keymap = k)} aria-label="Keyboard layout" aria-invalid={!!errors.keymap} />
					{#if errors.keymap}<Field.Error>{errors.keymap}</Field.Error>{/if}
				</Field.Field>
				<Field.Field data-invalid={!!errors.timezone}>
					<Field.Title>Time zone</Field.Title>
					<SearchSelect
						items={zones.map((z) => ({ value: z, label: z }))}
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
			</Field.Group>
		</Card.Content>
		<Card.Footer class="justify-end gap-2">
			{#if dirty}<Button variant="ghost" disabled={busy} onclick={discard}>Discard changes</Button>{/if}
			<Button type="submit" loading={busy} disabled={!dirty}>Save</Button>
		</Card.Footer>
	</form>
</Card.Root>
