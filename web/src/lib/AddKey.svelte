<script>
	// Asks for a public SSH key, pasted or from a .pub file. A private one never leaves the browser.
	// onadd({ key, name }): saves it; what the server says against it shows here, at its field
	import { focusError, plain, submit } from '#lib/form.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { isPrivate, noKeyText, privateText, readKey, splitKey } from '#lib/sshkey.js';
	import FileIcon from '@lucide/svelte/icons/file-key';

	let { open = $bindable(false), onadd } = $props();
	let key = $state('');
	let name = $state('');
	let named = false; // somebody typed a name
	let errors = $state({});
	let busy = $state(false);
	let form = $state(null);
	let fileInput = $state(null);
	$effect(() => {
		if (!open) return;
		key = name = '';
		named = false;
		errors = {};
	});

	function changed() {
		errors = isPrivate(key) ? { key: privateText } : {};
		if (!named) name = splitKey(key)[1];
	}
	async function pick(ev) {
		const f = ev.target.files[0];
		const text = f ? await readKey(f) : '';
		ev.target.value = '';
		if (!f) return;
		if (isPrivate(text)) errors = { key: privateText };
		else if (!text) errors = { key: noKeyText };
		else {
			key = text;
			changed();
		}
	}
	async function add(ev) {
		ev.preventDefault();
		if (isPrivate(key)) errors = { key: privateText };
		else {
			busy = true;
			// the name takes the place of the comment
			errors = await submit(() => onadd({ key: splitKey(key)[0], name }));
			busy = false;
			if (!errors) {
				errors = {};
				open = false;
				return;
			}
		}
		focusError(form);
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-lg">
		<form novalidate onsubmit={add} bind:this={form} class="grid min-w-0 gap-4">
			<Dialog.Header>
				<Dialog.Title>Add SSH key</Dialog.Title>
			</Dialog.Header>
			<Field.Field data-invalid={!!errors.key}>
				<Field.Label for="key">Public key</Field.Label>
				<Textarea id="key" bind:value={key} oninput={changed} placeholder="ssh-ed25519 AAAA…" class="max-h-48 min-h-24 font-mono break-all" aria-invalid={!!errors.key} {...plain} />
				{#if errors.key}<Field.Error>{errors.key}</Field.Error>{/if}
				<input type="file" accept=".pub,text/plain" hidden bind:this={fileInput} onchange={pick} />
				<Button variant="outline" size="sm" class="text-foreground w-fit!" onclick={() => fileInput.click()}><FileIcon /> Pick a .pub file</Button>
			</Field.Field>
			<Field.Field data-invalid={!!errors.name}>
				<Field.Label for="key-name">Name</Field.Label>
				<Input
					id="key-name"
					bind:value={name}
					oninput={() => {
						named = true;
						delete errors.name;
					}}
					placeholder="e.g. me@laptop"
					aria-invalid={!!errors.name}
					{...plain}
				/>
				{#if errors.name}<Field.Error>{errors.name}</Field.Error>{/if}
			</Field.Field>
			<Dialog.Footer>
				<Button variant="outline" onclick={() => (open = false)}>Cancel</Button>
				<Button type="submit" loading={busy}>Add key</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
