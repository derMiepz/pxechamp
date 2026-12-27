<script>
	// The API tokens. A new one is shown once, the server has only its hash.
	import { onMount } from 'svelte';
	import { api } from '#lib/api.js';
	import { copy } from '#lib/copy.js';
	import { ago, date, dateTime } from '#lib/format.js';
	import { focusError, plain, submit } from '#lib/form.js';
	import { run } from '#lib/store.svelte.js';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { toast } from 'svelte-sonner';
	import CheckIcon from '@lucide/svelte/icons/check';
	import CopyIcon from '@lucide/svelte/icons/copy';
	import KeyIcon from '@lucide/svelte/icons/key';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	const kinds = { read: 'Read', control: 'Control' };
	const lifetimes = { 0: 'Never', 30: '30 days', 90: '90 days', 365: '1 year' };

	let tokens = $state(null);
	const load = () => api.get('/tokens').then((list) => (tokens = list), (e) => e.status !== 401 && toast.error(e.message));
	onMount(load);
	const expired = (t) => t.expires_at && Date.parse(t.expires_at) <= Date.now();
	const used = (t) => (t.last_used ? `Used ${ago(t.last_used)}` : 'Never used');
	const expires = (t) => (expired(t) ? 'Expired' : t.expires_at ? `Expires ${date(t.expires_at)}` : 'Never expires');

	let open = $state(false), busy = $state(false);
	let name = $state(''), kind = $state('read'), days = $state('0');
	let errors = $state({});
	let made = $state(null), copied = $state(false);
	function add() {
		name = '';
		kind = 'read';
		days = '0';
		errors = {};
		made = null;
		copied = false;
		open = true;
	}
	async function create(ev) {
		ev.preventDefault();
		busy = true;
		const expires_at = days === '0' ? null : new Date(Date.now() + days * 86_400_000).toISOString();
		const failed = await submit(async () => (made = await api.post('/tokens', { name, kind, expires_at })));
		busy = false;
		errors = failed ?? {};
		if (failed) focusError(ev.target);
		else load();
	}
	function copyToken() {
		copied = copy(made.token);
		if (!copied) toast.error('Could not copy, select the token and copy it by hand');
	}

	let removing = $state(null); // stays while the question fades out
	let asking = $state(false);
	const remove = async () => {
		await run(() => api.del(`/tokens/${removing.id}`), 'Token deleted');
		await load();
	};
</script>

{#snippet addButton()}<Button onclick={add}><PlusIcon /> Create token</Button>{/snippet}

<Card.Root>
	<Card.Header>
		<Card.Title>API tokens</Card.Title>
		{#if tokens?.length}<Card.Action>{@render addButton()}</Card.Action>{/if}
	</Card.Header>
	<Card.Content>
		{#if tokens?.length}
			<!-- as ImageTable: below sm the rows stack and there is no header -->
			<div class="-mx-2">
				<Table.Root class="table-fixed max-sm:block">
					<Table.Header class="max-sm:hidden">
						<Table.Row class="hover:bg-transparent">
							<Table.Head>Name</Table.Head>
							<Table.Head class="w-24">Access</Table.Head>
							<Table.Head class="w-40">Last used</Table.Head>
							<Table.Head class="w-44">Expires</Table.Head>
							<Table.Head class="w-12"><span class="sr-only">Delete</span></Table.Head>
						</Table.Row>
					</Table.Header>
					<Table.Body class="max-sm:block">
						{#each tokens as t (t.id)}
							<Table.Row class="max-sm:flex max-sm:min-h-15 max-sm:items-center max-sm:px-2">
								<Table.Cell class="max-sm:min-w-0 max-sm:flex-1 max-sm:p-0 max-sm:py-2.5">
									<p class="truncate font-medium" title={t.name}>{t.name}</p>
									<p class="text-muted-foreground text-xs whitespace-normal sm:hidden">
										{kinds[t.kind]} · {used(t)} · <span class={expired(t) ? 'text-destructive' : ''}>{expires(t)}</span>
									</p>
								</Table.Cell>
								<Table.Cell class="max-sm:hidden">{kinds[t.kind]}</Table.Cell>
								<Table.Cell class="text-muted-foreground max-sm:hidden" title={t.last_used ? dateTime(t.last_used) : undefined}>{t.last_used ? ago(t.last_used) : 'Never'}</Table.Cell>
								<Table.Cell class="max-sm:hidden {expired(t) ? 'text-destructive' : 'text-muted-foreground'}">{expired(t) ? 'Expired' : t.expires_at ? date(t.expires_at) : 'Never'}</Table.Cell>
								<Table.Cell class="text-right max-sm:p-0">
									<Button
										variant="ghost"
										size="icon-sm"
										class="phone:size-11"
										aria-label="Delete {t.name}"
										title="Delete"
										onclick={() => {
											removing = t;
											asking = true;
										}}><TrashIcon /></Button
									>
								</Table.Cell>
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
			</div>
		{:else if tokens}
			<Empty.Root>
				<Empty.Header>
					<Empty.Media variant="icon"><KeyIcon /></Empty.Media>
					<Empty.Title>No API tokens yet</Empty.Title>
				</Empty.Header>
				<Empty.Content>{@render addButton()}</Empty.Content>
			</Empty.Root>
		{/if}
	</Card.Content>
</Card.Root>

{#snippet choice(options, label, get, set)}
	<!-- a click on the selected one would clear it -->
	<ToggleGroup.Root type="single" variant="outline" class="w-full" aria-label={label} bind:value={get, (v) => v && set(v)}>
		{#each Object.entries(options) as [value, text] (value)}
			<ToggleGroup.Item {value} class="phone:h-11 flex-1 px-1">{text}</ToggleGroup.Item>
		{/each}
	</ToggleGroup.Root>
{/snippet}

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		{#if made}
			<Dialog.Header>
				<Dialog.Title>Token for {made.name}</Dialog.Title>
				<Dialog.Description>Copy it now, it is shown only once.</Dialog.Description>
			</Dialog.Header>
			<div class="flex gap-2">
				<Input readonly value={made.token} aria-label="Token" class="phone:h-11 font-mono text-xs" onfocus={(ev) => ev.target.select()} />
				<Button variant="outline" size="icon" class="phone:size-11" title="Copy" aria-label="Copy the token" onclick={copyToken}>
					{#if copied}<CheckIcon />{:else}<CopyIcon />{/if}
				</Button>
			</div>
			<Dialog.Footer><Button onclick={() => (open = false)}>Done</Button></Dialog.Footer>
		{:else}
			<form novalidate onsubmit={create} class="grid min-w-0 gap-4">
				<Dialog.Header><Dialog.Title>Create token</Dialog.Title></Dialog.Header>
				<Field.Field data-invalid={!!errors.name}>
					<Field.Label for="token-name">Name</Field.Label>
					<Input id="token-name" bind:value={name} oninput={() => delete errors.name} placeholder="e.g. Home Assistant" aria-invalid={!!errors.name} {...plain} />
					{#if errors.name}<Field.Error>{errors.name}</Field.Error>{/if}
				</Field.Field>
				<Field.Field>
					<Field.Label>Access</Field.Label>
					{@render choice(kinds, 'Access', () => kind, (v) => (kind = v))}
					<Field.Description>{kind === 'read' ? 'Sees machines, images and settings.' : 'Can also set the next boot, start it, reboot machines and update images.'}</Field.Description>
				</Field.Field>
				<Field.Field data-invalid={!!errors.expires_at}>
					<Field.Label>Expires</Field.Label>
					{@render choice(lifetimes, 'Expires', () => days, (v) => (days = v))}
					{#if errors.expires_at}<Field.Error>{errors.expires_at}</Field.Error>{/if}
				</Field.Field>
				<Dialog.Footer>
					<Button variant="outline" onclick={() => (open = false)}>Cancel</Button>
					<Button type="submit" loading={busy}>Create token</Button>
				</Dialog.Footer>
			</form>
		{/if}
	</Dialog.Content>
</Dialog.Root>
<ConfirmDialog bind:open={asking} title="Delete {removing?.name}?" onconfirm={remove}>What uses this token no longer gets in.</ConfirmDialog>
