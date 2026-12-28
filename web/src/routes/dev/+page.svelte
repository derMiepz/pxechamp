<script>
	// Dev page, only in dev builds (-tags dev), reached from the DEV badge in the header: the theme
	// test page, the login, and (with the images) fake images. Its endpoints (/api/dev, dev.go)
	// exist only in dev builds.
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { data, run } from '#lib/store.svelte.js';
	import PaletteIcon from '@lucide/svelte/icons/palette';
	import KeyRoundIcon from '@lucide/svelte/icons/key-round';
	import ListPlusIcon from '@lucide/svelte/icons/list-plus';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	const dev = $derived(data.about?.build.dev);
	let info = $state(null); // GET /dev: { password_set, dev_password, fake_entries, fake_clients }
	let resetting = $state(false);
	const refresh = () => api.get('/dev').then((s) => (info = s), (err) => err.status !== 401 && toast.error(err.message));
	// once the layout knows it's a dev build
	$effect(() => {
		if (dev) refresh();
	});

	// fake images: made-up ones with a fake source in this server, through the real pipeline
	const scenarios = [
		['Up to date', 'installs 1.0'],
		['New version', 'installs 1.0, then its source offers 1.1: Update now'],
		['Checksum wrong', 'the download does not match its checksum'],
		['Source broken', 'resolve.js fails, the source answers 503'],
		['Extract broken', 'the download is no tar.gz'],
		['Slow download', '6 MiB in about 30 s, to watch the progress bar'],
		['Off', 'stays off, nothing is downloaded']
	];
	let faking = $state(false);
	async function fakes(add) {
		faking = true;
		await run(() => (add ? api.post('/dev/fake') : api.del('/dev/fake')), add ? 'Fake images added' : 'Fake images deleted');
		await refresh();
		faking = false;
	}

	// fake clients: one per state of the clients page, and one that boots right now
	const machines = [
		['Loaded', 'booted an installer'],
		['Failed', 'lost the connection in the initrd'],
		['Next boot set', 'boots Network info next time, older than a day'],
		['Skipped', 'its image was off, and so is that of its next boot'],
		['Never reached the menu', 'only asked for a boot file'],
		['Long hostname', 'has to be cut off'],
		['Booting now', 'pick, loading, loaded within 10 s']
	];
	let fakingClients = $state(false);
	async function fakeClients(add) {
		fakingClients = true;
		await run(() => (add ? api.post('/dev/clients') : api.del('/dev/clients')), add ? 'Fake machines added' : 'Fake machines deleted');
		await refresh();
		fakingClients = false;
	}

	async function resetPassword() {
		resetting = true;
		try {
			await api.post('/dev/reset-password');
			toast.success('Password reset to "dev"');
			await refresh();
		} catch (err) {
			if (err.status !== 401) toast.error(err.message);
		} finally {
			resetting = false;
		}
	}
</script>

<svelte:head><title>Dev · PXEChamp</title></svelte:head>

{#if data.about && !dev}
	<Empty.Root>
		<Empty.Header>
			<Empty.Title>Only in dev builds</Empty.Title>
			<Empty.Description>The dev page is there with <code>-tags dev</code> (scripts/watch.sh).</Empty.Description>
		</Empty.Header>
	</Empty.Root>
{:else if dev}
	<Card.Root>
		<Card.Header>
			<Card.Title>Theme test page</Card.Title>
			<Card.Description>Every element of the app with made-up data, in every theme, with the text contrast.</Card.Description>
			<Card.Action>
				<Button variant="outline" href="/themes"><PaletteIcon /> Open</Button>
			</Card.Action>
		</Card.Header>
	</Card.Root>

	<Card.Root>
		<Card.Header>
			<Card.Title>Setup and login</Card.Title>
			<Card.Description>
				Dev builds set the admin password "dev" on the first start, so there's no setup code to find in the log.
			</Card.Description>
		</Card.Header>
		<Card.Content class="flex flex-col gap-3 text-sm sm:flex-row sm:items-center sm:justify-between">
			<p class="text-muted-foreground">
				{#if !info}
					Checking…
				{:else if !info.password_set}
					No admin password set: the setup card shows.
				{:else if info.dev_password}
					The admin password is set, it's "dev".
				{:else}
					The admin password is set, it's no longer "dev".
				{/if}
			</p>
			<Button variant="outline" class="shrink-0" loading={resetting} onclick={resetPassword}>
				<KeyRoundIcon /> Reset to "dev"
			</Button>
		</Card.Content>
		<Card.Footer class="text-muted-foreground text-xs">Resetting logs out every other browser, this one stays.</Card.Footer>
	</Card.Root>

	<Card.Root>
		<Card.Header>
			<Card.Title>Fake images</Card.Title>
			<Card.Description>
				Made-up images in every state, to test the images page without downloads. Their source is this server
				(/fake/), and they run through the real update pipeline.
			</Card.Description>
			<Card.Action class="flex gap-2">
				{#if info?.fake_entries}
					<Button variant="outline" loading={faking} onclick={() => fakes(false)}><TrashIcon /> Clean up</Button>
				{/if}
				<Button loading={faking} onclick={() => fakes(true)}><ListPlusIcon /> {info?.fake_entries ? 'Start over' : 'Add'}</Button>
			</Card.Action>
		</Card.Header>
		<Card.Content>
			<ul class="grid gap-1.5 text-sm sm:grid-cols-2">
				{#each scenarios as [name, what] (name)}
					<li><span class="font-medium">Fake: {name.toLowerCase()}</span> <span class="text-muted-foreground">· {what}</span></li>
				{/each}
			</ul>
		</Card.Content>
		<Card.Footer class="text-muted-foreground text-xs">
			{info?.fake_entries ? `${info.fake_entries} fake images are on the images page.` : 'None added.'} Clean up deletes them with their files.
		</Card.Footer>
	</Card.Root>

	<Card.Root>
		<Card.Header>
			<Card.Title>Fake machines</Card.Title>
			<Card.Description>Made-up machines in every state, to test the page Machines without booting one.</Card.Description>
			<Card.Action class="flex gap-2">
				{#if info?.fake_clients}
					<Button variant="outline" loading={fakingClients} onclick={() => fakeClients(false)}><TrashIcon /> Clean up</Button>
				{/if}
				<Button loading={fakingClients} onclick={() => fakeClients(true)}><ListPlusIcon /> {info?.fake_clients ? 'Start over' : 'Add'}</Button>
			</Card.Action>
		</Card.Header>
		<Card.Content>
			<ul class="grid gap-1.5 text-sm sm:grid-cols-2">
				{#each machines as [name, what] (name)}
					<li><span class="font-medium">{name}</span> <span class="text-muted-foreground">· {what}</span></li>
				{/each}
			</ul>
		</Card.Content>
		<Card.Footer class="text-muted-foreground text-xs">
			{info?.fake_clients ? `${info.fake_clients} fake machines are on the page Machines.` : 'None added.'} Clean up deletes them.
		</Card.Footer>
	</Card.Root>
{/if}
