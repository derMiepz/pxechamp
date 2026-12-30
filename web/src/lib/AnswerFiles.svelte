<script>
	// Answer files of one's own for Windows Setup. They can hold passwords, so nobody gets to see them again.
	import { onMount } from 'svelte';
	import { api } from '#lib/api.js';
	import { run } from '#lib/store.svelte.js';
	import { focusError, isSaveKey, plain, submit } from '#lib/form.js';
	import { freeSpace } from '#lib/freespace.svelte.js';
	import CodeEditor, { loadEditor } from '#lib/CodeEditor.svelte';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { toast } from 'svelte-sonner';
	import FileIcon from '@lucide/svelte/icons/file-cog';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	let { files = [], reload } = $props();
	let open = $state(false), busy = $state(false), errors = $state({}), element = $state(null), picker = $state();
	let form = $state({ name: '', text: '' });
	const free = freeSpace(() => open);
	function add() {
		form = { name: '', text: '' };
		errors = {};
		open = true;
	}
	async function take(file) {
		if (!file) return;
		form.text = await file.text();
		form.name ||= file.name.replace(/\.xml$/i, '');
		errors = {};
	}
	onMount(() => void loadEditor().catch(() => {}));
	async function save(ev) {
		ev.preventDefault();
		if (busy || !form.text) return;
		busy = true;
		const refused = await submit(() => api.post('/install/answer-files', form));
		busy = false;
		errors = refused ?? {};
		if (refused) return focusError(element);
		await reload();
		open = false;
		toast.success('Answer file saved');
	}
	let removing = $state(null), asking = $state(false); // removing stays while the question fades out
	const remove = async () => {
		await run(() => api.del(`/install/answer-files/${removing.id}`), `${removing.name} deleted`);
		await reload();
	};
</script>

<svelte:window onkeydown={(ev) => open && isSaveKey(ev) && save(ev)} />

{#snippet addButton()}<Button onclick={add}><PlusIcon /> Add file</Button>{/snippet}

<Card.Root>
	<Card.Header>
		<Card.Title>Your own answer files</Card.Title>
		<Card.Description>Optional: your own autounattend.xml.</Card.Description>
		{#if files.length}<Card.Action>{@render addButton()}</Card.Action>{/if}
	</Card.Header>
	<Card.Content>
		{#if files.length}
			<Item.Group class="gap-0">
				{#each files as f (f.id)}
					<Item.Root role="listitem" class="rounded-none border-0 px-0 not-last:border-b">
						<Item.Content class="min-w-0">
							<Item.Title class="max-w-full"><span class="truncate">{f.name}</span></Item.Title>
							<Item.Description>{f.disks.length ? `Erases ${f.disks.join(', ')}` : 'Windows Setup asks for the disk'}</Item.Description>
						</Item.Content>
						<Button
							variant="ghost"
							size="icon-sm"
							aria-label="Delete {f.name}"
							title="Delete"
							onclick={() => {
								removing = f;
								asking = true;
							}}><TrashIcon /></Button
						>
					</Item.Root>
				{/each}
			</Item.Group>
		{:else}
			<Empty.Root>
				<Empty.Header>
					<Empty.Media variant="icon"><FileIcon /></Empty.Media>
					<Empty.Title>No answer files yet</Empty.Title>
				</Empty.Header>
				<Empty.Content>{@render addButton()}</Empty.Content>
			</Empty.Root>
		{/if}
	</Card.Content>
</Card.Root>

<Dialog.Root bind:open>
	<Dialog.Content
		class="max-sm:top-(--free-top,0px) max-sm:h-(--free,100dvh) max-sm:max-w-none max-sm:translate-y-0 max-sm:transition-none max-sm:rounded-none overflow-y-auto sm:max-h-[calc(100dvh-2rem)] sm:max-w-2xl"
		style={free.style}
		interactOutsideBehavior={form.text ? 'ignore' : 'close'}
	>
		<form
			novalidate
			onsubmit={save}
			bind:this={element}
			class="flex min-w-0 flex-col gap-4"
			ondragover={(e) => e.preventDefault()}
			ondropcapture={(e) => {
				if (!e.dataTransfer.files.length) return;
				e.preventDefault();
				take(e.dataTransfer.files[0]);
			}}
		>
			<Dialog.Header><Dialog.Title>Add answer file</Dialog.Title></Dialog.Header>
			<Field.Field data-invalid={!!errors.name}>
				<Field.Label for="answer-name">Name</Field.Label>
				<Input id="answer-name" bind:value={form.name} oninput={() => delete errors.name} aria-invalid={!!errors.name} {...plain} />
				{#if errors.name}<Field.Error>{errors.name}</Field.Error>{/if}
			</Field.Field>
			<Field.Field data-invalid={!!errors.text} class="flex-1">
				<CodeEditor
					bind:value={form.text}
					language="xml"
					oninput={() => delete errors.text}
					placeholder="Paste or drop the file"
					class="min-h-44 flex-1 sm:h-80 sm:flex-none"
					aria-label="Answer file"
					aria-invalid={!!errors.text}
				/>
				{#if errors.text}<Field.Error>{errors.text}</Field.Error>{/if}
				<Field.Description>
					It goes to the machine unencrypted, with the passwords in it. No file yet? Make one at
					<a href="https://unattend.tools/" target="_blank" rel="noreferrer">unattend.tools</a> or
					<a href="https://schneegans.de/windows/unattend-generator/" target="_blank" rel="noreferrer">schneegans.de</a>. Set the passwords here afterwards.
				</Field.Description>
				<input type="file" accept=".xml,text/xml" hidden bind:this={picker} onchange={(e) => (take(e.target.files[0]), (e.target.value = ''))} />
				<Button variant="link" size="sm" class="phone:h-11 w-fit! px-0 underline" onclick={() => picker.click()}>Pick a file</Button>
			</Field.Field>
			<Dialog.Footer class="max-sm:rounded-none">
				<Button variant="outline" onclick={() => (open = false)}>Cancel</Button>
				<Button type="submit" loading={busy} disabled={!form.text}>Save</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>

<ConfirmDialog bind:open={asking} title="Delete {removing?.name}?" onconfirm={remove}>
	The file is deleted, there is no copy of it.
</ConfirmDialog>
