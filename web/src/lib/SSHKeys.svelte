<script>
	// The SSH keys of every Quick install. Adding and removing save at once.
	import { api } from '#lib/api.js';
	import { run } from '#lib/store.svelte.js';
	import AddKey from '#lib/AddKey.svelte';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { toast } from 'svelte-sonner';
	import KeyIcon from '@lucide/svelte/icons/key';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	// keys: key_list of GET /install/defaults, reload gets it anew
	let { keys = [], reload } = $props();
	let adding = $state(false);
	let removing = $state(null); // stays while the question fades out
	let asking = $state(false);
	async function add(key) {
		await api.post('/install/keys', key);
		toast.success('SSH key added');
		reload();
	}
	const remove = async () => {
		await run(() => api.del(`/install/keys/${encodeURIComponent(removing.fingerprint)}`), 'SSH key removed');
		await reload();
	};
</script>

{#snippet addButton()}<Button onclick={() => (adding = true)}><PlusIcon /> Add key</Button>{/snippet}

<Card.Root>
	<Card.Header>
		<Card.Title>SSH keys</Card.Title>
		<Card.Description>Added to every new system.</Card.Description>
		{#if keys.length}<Card.Action>{@render addButton()}</Card.Action>{/if}
	</Card.Header>
	<Card.Content>
		{#if keys.length}
			<!-- as ImageTable: below sm the rows stack and there is no header -->
			<div class="-mx-2">
				<Table.Root class="table-fixed max-sm:block">
					<Table.Header class="max-sm:hidden">
						<Table.Row class="hover:bg-transparent">
							<Table.Head>Name</Table.Head>
							<Table.Head class="w-32">Type</Table.Head>
							<Table.Head class="w-[45%]">Fingerprint</Table.Head>
							<Table.Head class="w-12"><span class="sr-only">Remove</span></Table.Head>
						</Table.Row>
					</Table.Header>
					<Table.Body class="max-sm:block">
						{#each keys as k (k.fingerprint)}
							<Table.Row class="max-sm:flex max-sm:min-h-15 max-sm:items-center max-sm:px-2">
								<Table.Cell class="max-sm:min-w-0 max-sm:flex-1 max-sm:p-0 max-sm:py-2.5">
									<p class="truncate font-medium" title={k.name}>{k.name}</p>
									<p class="text-muted-foreground truncate font-mono text-xs sm:hidden">{k.type.replace('ssh-', '')} {k.fingerprint}</p>
								</Table.Cell>
								<Table.Cell class="text-muted-foreground truncate max-sm:hidden" title={k.type}>{k.type}</Table.Cell>
								<Table.Cell class="text-muted-foreground truncate font-mono text-xs max-sm:hidden" title={k.fingerprint}>{k.fingerprint}</Table.Cell>
								<Table.Cell class="text-right max-sm:p-0">
									<Button
										variant="ghost"
										size="icon-sm"
										aria-label="Remove {k.name}"
										title="Remove"
										onclick={() => {
											removing = k;
											asking = true;
										}}><TrashIcon /></Button
									>
								</Table.Cell>
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
			</div>
		{:else}
			<Empty.Root>
				<Empty.Header>
					<Empty.Media variant="icon"><KeyIcon /></Empty.Media>
					<Empty.Title>No SSH keys yet</Empty.Title>
				</Empty.Header>
				<Empty.Content>{@render addButton()}</Empty.Content>
			</Empty.Root>
		{/if}
	</Card.Content>
</Card.Root>

<AddKey bind:open={adding} onadd={add} />
<ConfirmDialog bind:open={asking} title="Remove {removing?.name}?" confirm="Remove" onconfirm={remove}>
	New systems no longer get it, installed ones keep it.
</ConfirmDialog>
