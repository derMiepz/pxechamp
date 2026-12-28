<script>
	// The post-install scripts, for cloud-init of the new systems. Everything saves at once.
	import { api } from '#lib/api.js';
	import { run } from '#lib/store.svelte.js';
	import { focusError, plain, submit } from '#lib/form.js';
	import { freeSpace } from '#lib/freespace.svelte.js';
	import { scriptTypes } from '#lib/format.js';
	import CodeEditor from '#lib/CodeEditor.svelte';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { toast } from 'svelte-sonner';
	import PencilIcon from '@lucide/svelte/icons/pencil';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import ScriptIcon from '@lucide/svelte/icons/scroll-text';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	// scripts: those of GET /install/defaults, reload gets them anew
	let { scripts = [], reload } = $props();
	const firstLines = {
		script: `#!/bin/sh
# Runs once as root, at the first start of the new system.
#
# Variables:
#   $DISTRO            debian, ubuntu, almalinux or rocky
#   $DISTRO_VERSION    13, 26.04, 10 ...
#   $PKG_MANAGER       apt or dnf
#   $INSTALL_USER      the user you chose
#   $INSTALL_HOSTNAME  the name of the machine
#   $PXECHAMP_URL      the address of PXEChamp
#
# Example, remove the # in front to use it:
# if [ "$PKG_MANAGER" = apt ]; then
#   apt-get update
#   apt-get install -y git
# else
#   dnf install -y git
# fi

`,
		'cloud-init': `#cloud-config
# Runs once as root, at the first start of the new system.
#
# Example, remove the # in front to use it:
# packages: [git]
# runcmd:
#   - systemctl enable --now fstrim.timer

`
	};
	// a phone is too narrow for two columns
	if (globalThis.matchMedia?.('(width < 40rem)').matches) firstLines.script = firstLines.script.replace(/^#   (\$\w+) +/gm, '#   $1\n#     ');
	const placeholders = {
		script: '#!/bin/sh\napt-get update\napt-get install -y htop',
		'cloud-init': '#cloud-config\npackages: [htop]'
	};

	let open = $state(false);
	let id = $state(''); // '' = a new one
	let form = $state({ name: '', type: 'script', text: '' });
	let before = $state('');
	let errors = $state({});
	let busy = $state(false);
	let element = $state(null);
	let broken = $state(null); // where the YAML can not be read
	const isShell = /^(#!.*\b(ba|da|k|z)?sh\b.*)?$/; // the first line
	const language = $derived(form.type === 'cloud-init' ? 'yaml' : isShell.test(form.text.split('\n', 1)[0]) ? 'shell' : 'plain');
	const dirty = $derived(JSON.stringify(form) !== before);
	function edit(s) {
		id = s?.id ?? '';
		form = s ? { name: s.name, type: s.type, text: s.text } : { name: '', type: 'script', text: firstLines.script };
		before = JSON.stringify(form);
		errors = {};
		broken = null;
		open = true;
	}
	function setType(type) {
		if (!type) return;
		if (!form.text.trim() || form.text.trim() === firstLines[form.type].trim()) form.text = firstLines[type];
		form.type = type;
		delete errors.text;
	}
	async function save(stay) {
		if (busy || !dirty) return;
		busy = true;
		const sent = $state.snapshot(form);
		const refused = await submit(() => (id ? api.put(`/install/scripts/${id}`, sent) : api.post('/install/scripts', { ...sent, always: true })));
		errors = refused ?? {};
		if (!refused) {
			await reload();
			id ||= scripts.find((s) => s.name === sent.name.trim())?.id ?? '';
			before = JSON.stringify(sent);
			open = stay;
			toast.success('Script saved');
		}
		busy = false;
		if (refused) focusError(element);
	}
	// Ctrl+S saves and goes on, instead of the dialog of the browser
	function onkeydown(ev) {
		if (!open || ev.key.toLowerCase() !== 's' || !(ev.ctrlKey || ev.metaKey) || ev.shiftKey || ev.altKey) return;
		ev.preventDefault();
		save(true);
	}
	async function setAlways(s, always) {
		await run(() => api.put(`/install/scripts/${s.id}`, { always }));
		await reload();
	}

	// on a phone the dialog takes the part of the page that the keyboard leaves free
	const free = freeSpace(() => open);

	let removing = $state(null); // stays while the question fades out
	let asking = $state(false);
	const remove = async () => {
		await run(() => api.del(`/install/scripts/${removing.id}`), `${removing.name} removed`);
		await reload();
	};
</script>

<svelte:window {onkeydown} />

{#snippet addButton()}<Button onclick={() => edit()}><PlusIcon /> Add script</Button>{/snippet}

<Card.Root>
	<Card.Header>
		<Card.Title>Post-install scripts</Card.Title>
		<Card.Description>Run once as root in a new system, in this order.</Card.Description>
		{#if scripts.length}<Card.Action>{@render addButton()}</Card.Action>{/if}
	</Card.Header>
	<Card.Content>
		{#if scripts.length}
			<!-- as ImageTable: below sm the rows stack and there is no header -->
			<div class="-mx-2">
				<Table.Root class="table-fixed max-sm:block">
					<Table.Header class="max-sm:hidden">
						<Table.Row class="hover:bg-transparent">
							<Table.Head>Name</Table.Head>
							<Table.Head class="w-32">Type</Table.Head>
							<Table.Head class="w-28">Always on</Table.Head>
							<Table.Head class="w-24"><span class="sr-only">Edit and remove</span></Table.Head>
						</Table.Row>
					</Table.Header>
					<Table.Body class="max-sm:block">
						{#each scripts as s (s.id)}
							<Table.Row class="max-sm:flex max-sm:min-h-15 max-sm:items-center max-sm:gap-3 max-sm:px-2">
								<Table.Cell class="max-sm:min-w-0 max-sm:flex-1 max-sm:p-0 max-sm:py-2.5">
									<p class="truncate font-medium" title={s.name}>{s.name}</p>
									<p class="text-muted-foreground truncate text-xs sm:hidden">{scriptTypes[s.type]}{s.always ? ' · always on' : ''}</p>
									{#if s.warning}<p class="text-warning text-xs break-words whitespace-normal">{s.warning}</p>{/if}
								</Table.Cell>
								<Table.Cell class="text-muted-foreground max-sm:hidden">{scriptTypes[s.type]}</Table.Cell>
								<Table.Cell class="max-sm:p-0">
									<Switch aria-label="{s.name}: always on" title="Always on" bind:checked={() => s.always, (on) => setAlways(s, on)} />
								</Table.Cell>
								<Table.Cell class="text-right max-sm:p-0">
									<Button variant="ghost" size="icon-sm" aria-label="Edit {s.name}" title="Edit" onclick={() => edit(s)}><PencilIcon /></Button>
									<Button
										variant="ghost"
										size="icon-sm"
										aria-label="Remove {s.name}"
										title="Remove"
										onclick={() => {
											removing = s;
											asking = true;
										}}><TrashIcon /></Button
									>
								</Table.Cell>
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
			</div>
			<p class="text-muted-foreground mt-4 text-xs">If a script is not always on, tick it on the page of the machine.</p>
		{:else}
			<Empty.Root>
				<Empty.Header>
					<Empty.Media variant="icon"><ScriptIcon /></Empty.Media>
					<Empty.Title>No scripts yet</Empty.Title>
				</Empty.Header>
				<Empty.Content>{@render addButton()}</Empty.Content>
			</Empty.Root>
		{/if}
	</Card.Content>
</Card.Root>

<Dialog.Root bind:open>
	<!-- a click beside it or Esc must not take away what was typed -->
	<Dialog.Content
		class="max-sm:top-(--free-top,0px) max-sm:h-(--free,100dvh) max-sm:max-w-none max-sm:translate-y-0 max-sm:transition-none max-sm:rounded-none overflow-y-auto sm:max-h-[calc(100dvh-2rem)] sm:max-w-2xl"
		style={free.style}
		interactOutsideBehavior={dirty ? 'ignore' : 'close'}
		escapeKeydownBehavior={dirty ? 'ignore' : 'close'}
		onOpenAutoFocus={(e) => {
			e.preventDefault(); // the link is the first one
			element?.querySelector(id ? 'textarea, .cm-content' : 'input').focus();
		}}
	>
		<form novalidate onsubmit={(ev) => (ev.preventDefault(), save(false))} bind:this={element} class="flex min-w-0 flex-col gap-4">
			<Dialog.Header>
				<Dialog.Title>{id ? 'Edit script' : 'Add script'}</Dialog.Title>
			</Dialog.Header>
			<Field.Field data-invalid={!!errors.name}>
				<Field.Label for="script-name">Name</Field.Label>
				<Input id="script-name" bind:value={form.name} oninput={() => delete errors.name} aria-invalid={!!errors.name} {...plain} />
				{#if errors.name}<Field.Error>{errors.name}</Field.Error>{/if}
			</Field.Field>
			<ToggleGroup.Root type="single" variant="outline" class="w-full" aria-label="Type" bind:value={() => form.type, setType}>
				{#each Object.entries(scriptTypes) as [type, label] (type)}
					<ToggleGroup.Item value={type} class="flex-1">{label}</ToggleGroup.Item>
				{/each}
			</ToggleGroup.Root>
			<Field.Field data-invalid={!!errors.text} class="flex-1">
				<CodeEditor
					bind:value={form.text}
					bind:broken
					{language}
					oninput={() => delete errors.text}
					placeholder={placeholders[form.type]}
					class="min-h-44 flex-1 sm:h-96 sm:flex-none"
					aria-label="Script"
					aria-describedby="script-hint"
					aria-invalid={!!errors.text}
				/>
				{#if errors.text}<Field.Error>{errors.text}</Field.Error>{/if}
				<div id="script-hint" class="grid gap-1">
					<p role="status" class="text-warning text-sm">{broken ? `Broken YAML in line ${broken.line}: ${broken.reason}` : ''}</p>
					<Field.Description>
						Don't put passwords in here: it is sent unencrypted.
						<span class="max-sm:hidden">Esc, then Tab leaves the field.</span>
					</Field.Description>
				</div>
			</Field.Field>
			<Dialog.Footer class="max-sm:rounded-none">
				<Button variant="outline" onclick={() => (open = false)}>Cancel</Button>
				<Button type="submit" loading={busy} disabled={!dirty}>Save</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>

<ConfirmDialog bind:open={asking} title="Remove {removing?.name}?" confirm="Remove" onconfirm={remove}>
	The script is deleted, there is no copy of it.
</ConfirmDialog>
