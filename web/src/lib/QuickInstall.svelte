<script>
	// Quick install and Windows Unattended on the page of their machine, all at one spot: it starts, its overview with a question
	// behind each line (as at the machine, install.sh), the last question, how it goes, and the end.
	import { tick, untrack } from 'svelte';
	import { page } from '$app/state';
	import { api } from '#lib/api.js';
	import { NETWORK_FIRST, atScreen, installStates, networkLate, scriptsText, scriptTypes } from '#lib/format.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Progress } from '#lib/components/ui/progress/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import * as RadioGroup from '#lib/components/ui/radio-group/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import PasswordButtons from '#lib/PasswordButtons.svelte';
	import SearchSelect from '#lib/SearchSelect.svelte';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { focusError, plain, submit } from '#lib/form.js';
	import { freeSpace } from '#lib/freespace.svelte.js';
	import { isPrivate, noKeyText, privateText, readKey, splitKey } from '#lib/sshkey.js';
	import { data } from '#lib/store.svelte.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import { guessKeymap, keymapItems } from '#lib/keymaps.js';

	// step: where it is, for the card around it (MachineCard.svelte)
	// name: what the tab says
	// details: GET /v1/machines/MAC, onscripts: shows the output of the post-install scripts
	let { c, details, onscripts, step = $bindable(''), name = $bindable('') } = $props();
	const mac = $derived(c.mac);

	// browsers may know a zone by its old name (Asia/Calcutta), the list has the new one
	const canonical = (timeZone) => {
		try {
			return new Intl.DateTimeFormat('en', { timeZone }).resolvedOptions().timeZone;
		} catch {
			return '';
		}
	};
	function browserZone(zones) {
		const here = Intl.DateTimeFormat().resolvedOptions().timeZone;
		return zones.includes(here) ? here : (zones.find((z) => canonical(z) === here) ?? '');
	}

	let status = $state(null); // GET /install/MAC, or { state: 'starting' }
	let offer = $state(null);
	let form = $state(null);
	let proposed = ''; // the random password, '' = there is a saved one
	let seen = ''; // the disks and the one that somebody picked by hand, both as they were (JSON)
	let picked = '';
	let secret = $state(null); // { user, password } at the end, kept here: the server forgets them after 5 minutes
	let visible = $state(false); // the random password, on a stream nobody shall see it
	let review = $state(false); // the last question, below the overview
	let last = $state(); // its element
	let errors = $state({}); // by the field of the form
	let asked = $state(''); // the line whose question is open
	let draft = $state(null); // its answer, until OK
	let question = $state(); // the form in the dialog
	const free = freeSpace(() => !!asked);
	$effect(() => {
		// the field stays in sight when the keyboard comes up
		if (free.style) tick().then(() => question?.contains(document.activeElement) && document.activeElement.scrollIntoView({ block: 'nearest' }));
	});
	let pasted = $state(''), keyError = $state(''), keyFile = $state(), adding = false; // a key that is not in the list yet
	let busy = $state(false);

	const suffix = Math.random().toString(16).slice(2, 6).padEnd(4, '0');
	const windows = $derived(offer?.windows);
	let unattended = $state(false); // stays when it is off the machine
	$effect(() => {
		if (c.install) unattended = !!c.install.unattended;
		name = unattended ? 'Unattended' : 'Quick install';
	});
	const suggested = (image) => `${windows ? 'win' : image.split('-')[0] || 'server'}-${suffix}`;
	const suggestedUser = (image) => (windows ? (windows.server ? 'Administrator' : offer.defaults.user || 'user') : offer?.defaults.user || image.split('-')[0]);
	// the name and the user follow the system until somebody types others
	function follows(answers) {
		const image = answers.image;
		if (form.hostname === suggested(form.image)) answers.hostname = suggested(image);
		if (form.user === suggestedUser(form.image)) answers.user = suggestedUser(image);
	}

	async function start(id) {
		const { offer: o } = await api.get(`/install/${mac}?offer=1`);
		if (!o) return;
		const image = o.image || (o.systems[0]?.id ?? '');
		offer = { ...o, id };
		secret = null;
		form = {
			image,
			file: '', // the ID of an answer file of one's own, '' = none
			hostname: suggested(image),
			user: suggestedUser(image),
			moreKeys: [], // for this installation only
			keysOff: [], // fingerprints
			scripts: {}, // those that were ticked or not here, by ID
			network: 'dhcp',
			address: o.address,
			gateway: o.gateway,
			dns: o.dns || o.gateway,
			timezone: o.zones.includes(o.defaults.timezone) ? o.defaults.timezone : browserZone(o.zones),
			keymap: o.defaults.keymap || guessKeymap(o.keymaps),
			...form // started again, or other disks: what was typed stays
		};
		// the random password is a new one after each start of the installer
		if (form.password === undefined || form.password === proposed) form.password = o.password;
		proposed = o.password;
		visible = false; // whoever looked at the last one did not ask for this one
		// a single disk is filled in, as at the machine. Of several only the one that somebody picked, while it is the same
		const same = o.disks.find((d) => JSON.stringify(d) === picked);
		if (!same) picked = '';
		form.disk = (same ?? (o.disks.length === 1 ? o.disks[0] : null))?.name ?? '';
		if (asked === 'disk') draft.disk = form.disk;
		// other disks than before: the last question comes once more
		if (JSON.stringify(o.disks) !== seen) review = false;
		seen = JSON.stringify(o.disks);
	}

	const phase = $derived(c.install && !atScreen(c) ? (c.install.state === 'starting' ? 'starting' : 'there') : '');

	// it is not on the machine any more: an end stays to be read, and what was typed stays in form
	function lost() {
		if (status?.state === 'starting') status = null;
		else if (status && !['done', 'failed'].includes(status.state)) status = { state: 'none' };
	}

	// asks as long as the page is open: that is also how the machine knows that somebody answers here
	$effect(() => {
		if (phase === 'starting') {
			status = { state: 'starting' };
			review = false;
		}
		if (!phase) untrack(lost);
		if (phase !== 'there') return;
		let timer;
		let gone = false;
		async function ask() {
			try {
				const s = await api.get(`/install/${mac}`);
				if (gone) return;
				if (s.state === 'waiting' && s.id !== offer?.id) await start(s.id);
				if (gone) return;
				if (s.state === 'none') lost();
				else status = s;
				if (s.password) secret = { user: s.user, password: s.password };
			} catch {
				// the server or the network is gone for a moment, a lost session shows the login
			}
			if (!gone) timer = setTimeout(ask, 2000);
		}
		ask();
		return () => {
			gone = true;
			clearTimeout(timer);
		};
	});

	// the machine is in its boot menu again
	$effect(() => {
		if (c.screen && status?.state === 'none') status = null;
	});

	// no word for much longer than the start takes
	const LATE = $derived(c.last?.label.includes('Windows') ? 400 : 120);
	let late = $state(false);
	$effect(() => {
		if (phase !== 'starting') return;
		const seconds = c.install.seconds ?? 0;
		late = seconds >= LATE;
		const timer = setTimeout(() => (late = true), (LATE - seconds) * 1000);
		return () => clearTimeout(timer);
	});

	let card = $state();
	// where the QR code at the machine and the page Quick install lead
	const linked = $derived(page.url.hash === '#quick-install');

	const shown = $derived(status?.state ?? (linked && !c.install && !c.screen ? 'none' : ''));
	const steps = { waiting: 'overview', answered: 'run', started: 'run', loading: 'run', writing: 'run', finishing: 'run' };
	$effect(() => {
		step = shown === 'starting' && late ? 'late' : shown === 'none' && status ? (secret ? 'end' : 'lost') : (steps[shown] ?? shown);
	});
	// the end stays until the machine starts something else than its new system
	let ended;
	$effect(() => {
		const { at, label } = c.last ?? {};
		if (!['done', 'failed'].includes(status?.state)) ended = undefined;
		else if (ended === undefined) ended = at ?? '';
		else if (at !== ended && label !== data.entries.find((e) => e.id === 'local')?.name) status = secret = null;
	});

	// the saved keys and those that were added here, all on at first
	const keysOf = (f) => {
		const saved = offer.defaults.key_list ?? [];
		return [...saved, ...f.moreKeys.filter((k) => !saved.some((s) => s.fingerprint === k.fingerprint))];
	};
	const keysOn = $derived(form ? keysOf(form).filter((k) => !form.keysOff.includes(k.fingerprint)) : []);
	// a pasted key is a new row at once, one that is wrong stays in the field. Its name is its comment
	async function addKey(text) {
		if (adding) return false;
		pasted = text;
		if (isPrivate(text)) keyError = privateText;
		else {
			adding = true;
			const [key, comment] = splitKey(text);
			let k;
			const ask = (name) => submit(async () => (k = await api.post('/install/keys', { key, name, check: true })));
			let refused = await ask(comment);
			if (refused?.name) refused = await ask(''); // a comment that is no name: the server makes one
			adding = false;
			if (asked !== 'keys') return false;
			if (k && keysOf(draft).some((o) => o.fingerprint === k.fingerprint)) keyError = 'This key is in the list already.';
			else if (refused) keyError = refused.key ?? '';
			else {
				draft.moreKeys.push(k);
				pasted = keyError = '';
				return true;
			}
		}
		question?.querySelector('#new-key')?.focus();
		return false;
	}
	async function addFile(file) {
		if (!file) return;
		const text = await readKey(file);
		if (text) await addKey(text);
		else keyError = noKeyText;
	}

	const scripts = $derived(offer?.defaults.scripts ?? []);
	const scriptsOn = $derived(scripts.filter((s) => form.scripts[s.id] ?? s.always));

	// an answer file of one's own says itself which disks it erases
	const files = $derived((windows && offer.defaults.answer_files) || []);
	const own = $derived(files.find((f) => f.id === form?.file));
	const picking = $derived(offer?.systems.find((s) => s.id === form.image));
	const system = $derived(own?.name ?? picking?.label);
	const disk = $derived(own ? { name: own.disks.join(', '), has: offer.disks.filter((d) => own.disks.includes(d.name)).flatMap((d) => d.has) } : offer?.disks.find((d) => d.name === form.disk));
	const gb = (n) => `${Math.round(n / 1e9)} GB`;
	const keymaps = $derived(keymapItems(offer?.keymaps ?? []));
	const listed = (list) => (list.length ? `${list.length}: ${list.map((x) => x.name).join(', ')}` : 'none');
	const holds = (d) => (d.has.length ? `Holds ${d.has.join(', ')}` : 'Empty');
	const twin = $derived(disk && offer.disks.some((d) => d !== disk && d.size === disk.size && d.model === disk.model)); // looks the same

	// the lines, in the order and the words of the overview at the machine: what stands there, a note, the
	// question, a hint, and the fields of the form that it answers
	const lines = $derived.by(() => {
		if (!form) return {};
		const random = offer.password && form.password === offer.password;
		const file = files.length && {
			file: { label: 'Answer file', value: own?.name ?? 'None', note: own && (own.disks.length ? `Erases ${disk.name}. ${holds(disk)}` : 'Windows Setup asks for the disk'), ask: 'Answer file', fields: ['file'] }
		};
		if (own) return file; // it says all the rest
		const all = {
			...file,
			system: { label: 'System', value: system ?? 'Pick one', ask: 'What to install', fields: ['image'] },
			disk: {
				label: 'Disk',
				value: disk ? [disk.name, gb(disk.size), disk.model, twin && disk.serial].filter(Boolean).join(' · ') : offer.disks.length ? `Pick one of ${offer.disks.length}` : 'None found',
				note: disk && holds(disk),
				ask: `Where to install ${system ?? 'it'}`,
				hint: 'Nothing is erased before the last question.',
				fields: ['disk']
			},
			name: { label: 'Name', value: form.hostname, ask: 'Name of the new machine', fields: ['hostname'] },
			...(!windows?.server && { user: { label: 'User', value: form.user, ask: 'Name of the user', fields: ['user'] } }),
			password: {
				label: 'Password',
				value: random ? form.password : form.password ? 'as typed' : offer.defaults.saved ? 'saved in the web UI' : 'Type one',
				secret: random,
				ask: `Password of ${form.user}`,
				hint: random ? 'A random one, shown again at the end.' : '',
				fields: ['password']
			},
			...(!windows && {
				keys: { label: 'SSH keys', value: listed(keysOn), ask: `SSH keys of ${form.user}`, hint: 'With a key, SSH takes no password. New ones are only for this installation.', fields: ['moreKeys', 'keysOff'], errors: ['keys'] },
				network: { label: 'Network', value: form.network === 'dhcp' ? 'DHCP' : form.address, ask: 'Address of the new machine', fields: ['network', 'address', 'gateway', 'dns'] }
			}),
			zone: { label: 'Time zone', value: form.timezone || 'Pick one', ask: 'Time zone', fields: ['timezone'] },
			keyboard: { label: 'Keyboard', value: keymaps.find((k) => k.value === form.keymap)?.label ?? 'Pick one', ask: 'Keyboard of the machine', fields: ['keymap'] },
			...(!windows && scripts.length && {
				scripts: { label: 'Scripts', value: listed(scriptsOn), ask: 'Post-install scripts', fields: ['scripts'] }
			})
		};
		return picking?.whole ? { system: all.system, disk: all.disk } : all;
	});
	const half = $derived(Math.ceil(Object.keys(lines).length / 2)); // the rows of each column
	const errorOf = (id) => fieldsOf(id).map((f) => (id === asked ? before : errors)[f]).find(Boolean);

	let before = $state({}); // the errors of the line when its question opened
	function openLine(id) {
		review = false;
		before = Object.fromEntries(fieldsOf(id).filter((f) => errors[f]).map((f) => [f, errors[f]]));
		draft = Object.fromEntries(lines[id].fields.map((f) => [f, $state.snapshot(form[f])]));
		pasted = keyError = '';
		asked = id;
	}

	const fieldsOf = (id) => lines[id].errors ?? lines[id].fields;
	const without = (id) => Object.fromEntries(Object.entries(errors).filter(([f]) => !fieldsOf(id).includes(f)));
	// closed without OK: the line keeps its answer, and what was wrong with the other one goes
	function leave() {
		errors = { ...without(asked), ...before };
		asked = '';
	}

	async function check(f, confirm = false) {
		const { file: id, network, moreKeys, keysOff, scripts: ticked, ...answers } = f;
		if (network === 'dhcp') Object.assign(answers, { address: '', gateway: '', dns: '' });
		const file = files.find((x) => x.id === id);
		if (file) Object.assign(answers, { image: `file:${id}`, disk: file.disks.join(', ') });
		for (const k in answers) if (k !== 'password') answers[k] = answers[k].trim();
		answers.keys = keysOf(f)
			.filter((k) => !keysOff.includes(k.fingerprint))
			.map((k) => k.line)
			.join('\n');
		answers.scripts = scripts.filter((s) => ticked[s.id] ?? s.always).map((s) => s.id);
		const refused = await submit(() => api.put(`/install/${mac}`, { ...answers, id: offer.id, confirm }));
		return file && refused?.image ? { file: refused.image } : refused;
	}

	// OK: what the server says against this answer shows here, what it says against others at their lines
	async function keep() {
		const id = asked;
		if (id === 'keys' && pasted.trim() && !(await addKey(pasted))) return;
		const answers = $state.snapshot(draft);
		if (id === 'system') follows(answers);
		const disks = seen;
		busy = true;
		const refused = (await check({ ...form, ...answers })) ?? {};
		busy = false;
		if (asked !== id || seen !== disks) return; // closed meanwhile, or the machine has other disks: look again
		const mine = fieldsOf(id).filter((f) => refused[f]);
		errors = { ...without(id), ...Object.fromEntries(mine.map((f) => [f, refused[f]])) };
		if (mine.length) return focusError(question);
		if (id === 'disk') picked = JSON.stringify(offer.disks.find((d) => d.name === answers.disk));
		Object.assign(form, answers);
		asked = '';
	}

	// the last question opens where Install was: the second click of a double click must do nothing there
	let armed = $state(false), arming;
	async function send(confirm) {
		if (confirm && !armed) return;
		const disks = seen;
		busy = true;
		const refused = await check(form, confirm);
		busy = false;
		if (!confirm && (asked || seen !== disks)) return; // a line was opened meanwhile, or the machine has other disks: look again
		errors = refused ?? {};
		if (refused) {
			review = false;
			await tick();
			card?.querySelector('[data-refused]')?.focus();
		} else if (confirm) {
			status = { ...status, state: 'answered' };
			visible = false;
			if (!own && !picking.whole && form.password && form.password === offer.password) secret = { user: form.user.trim(), password: form.password };
		} else {
			review = true;
			armed = false;
			clearTimeout(arming);
			arming = setTimeout(() => (armed = true), 700);
			await tick();
			last?.querySelector('[data-keep]')?.focus({ preventScroll: true }); // Keep: Enter erases nothing
		}
	}
	async function leaveQuestion() {
		review = false;
		await tick();
		card?.querySelector('[data-install]')?.focus({ preventScroll: true });
	}

	const messages = $derived({
		none: status
			? [`No word from ${name} any more`, `The machine was restarted, turned off or lost its network. Start ${name} there again.`]
			: ['Quick install is not running', 'Start it from the boot menu or as the next boot.'],
		conflict: ['Two installers say that they are this machine', 'Go on at the machine, with its keyboard.'],
		keyboard: ['Somebody goes on at the machine', `To go on here, start ${name} again.`]
	});
</script>

{#snippet text(id, label, hint, props = {})}
	<Field.Field data-invalid={!!errors[id]}>
		<!-- the only field of a question has the question above it -->
		<Field.Label for={id} class={asked !== 'network' && 'sr-only'}>{label}</Field.Label>
		<Input {id} bind:value={draft[id]} oninput={() => delete errors[id]} aria-invalid={!!errors[id]} {...plain} class="h-10 md:text-base" {...props} />
		{@render problem(id)}
		{#if hint}<Field.Description>{hint}</Field.Description>{/if}
	</Field.Field>
{/snippet}

{#snippet problem(id)}{#if errors[id]}<Field.Error>{errors[id]}</Field.Error>{/if}{/snippet}

{#snippet row(label, value, note, noteClass = 'text-muted-foreground text-sm', valueClass = '')}
	<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
		<dt class="text-muted-foreground text-sm">{label}</dt>
		<dd class="min-w-0 break-words">
			<span class={valueClass}>{value}</span>
			{#if note}<span class="{noteClass} block whitespace-pre-line">{note}</span>{/if}
		</dd>
	</div>
{/snippet}

{#snippet hidden()}<span aria-hidden="true">••••••••••••</span><span class="sr-only">hidden</span>{/snippet}

{#snippet login()}
	{@render row('User', secret.user, '', '', 'font-mono text-xl font-semibold')}
	<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
		<dt class="text-muted-foreground text-sm">Password</dt>
		<dd class="flex min-w-0 items-center gap-1">
			<span class="min-w-0 font-mono text-xl font-semibold break-words {visible ? 'select-all' : ''}">{#if visible}{secret.password}{:else}{@render hidden()}{/if}</span>
			<PasswordButtons value={secret.password} bind:shown={visible} />
		</dd>
	</div>
{/snippet}

{#if shown}
<div bind:this={card} class="flex flex-col gap-(--card-spacing)">
{#if shown === 'starting'}
	<!-- before that its tab can not be picked (MachineCard.svelte) -->
	{#if late}
		<Card.Header>
			<Card.Title class="text-xl">No word from {name} yet</Card.Title>
			<Card.Description>Look at the screen of the machine:</Card.Description>
		</Card.Header>
		<Card.Content>
			<ul class="list-disc space-y-1.5 pl-5 text-sm">
				<li>It says what it waits for: check the network cable and DHCP.</li>
				<li>It is dark, stands still or shows an error: restart the machine, it needs {unattended ? 4 : 2} GB of RAM.</li>
				{#if !unattended}<li>It shows the overview of Quick install: go on there, with the keyboard.</li>{/if}
			</ul>
		</Card.Content>
	{/if}
{:else if messages[shown]}
	<Card.Header>
		<Card.Title>{messages[shown][0]}</Card.Title>
		<Card.Description>{messages[shown][1]}</Card.Description>
	</Card.Header>
	{#if shown === 'none' && secret}
		<!-- a phone that slept may have missed the end -->
		<Card.Content>
			<p class="text-sm">If the installation is through, this is the login. Note it down: it is shown only here.</p>
			<dl class="divide-y">{@render login()}</dl>
		</Card.Content>
	{/if}
{:else if status.state !== 'waiting' && installStates[status.state]}
	<Card.Header>
		<Card.Title class="text-xl">Installing {status.hostname}</Card.Title>
		<Card.Description>{installStates[status.state]}{status.percent ? ` · ${status.percent} %` : ''}</Card.Description>
	</Card.Header>
	<Card.Content><Progress value={status.percent} aria-label={installStates[status.state]} /></Card.Content>
{:else if status.state === 'done'}
	<Card.Header>
		<Card.Title class="text-xl">{status.hostname} is installed</Card.Title>
		{#if secret}
			<Card.Description>Note down the password: after 5 minutes it is gone when you leave this page.</Card.Description>
		{:else if status.page}
			<Card.Description>In a few minutes, go on at <a href={status.page} target="_blank" rel="noreferrer" class="text-foreground underline">{status.page.replace('http://', '')}</a></Card.Description>
		{:else if !status.user}
			<Card.Description>If the machine shows a password, note it down and press Enter there.</Card.Description>
		{/if}
	</Card.Header>
	<Card.Content>
		<dl class="divide-y">
			{#if secret}{@render login()}{/if}
			{@render row('Name', status.hostname)}
			{@render row('Address', status.address || (status.page ? 'From DHCP, its screen shows it' : windows ? 'From DHCP' : 'From DHCP, the login screen shows it'))}
			{#if details.installed?.scripts && details.installed.hostname === status.hostname}
				<div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[9rem_1fr]">
					<dt class="text-muted-foreground text-sm">Post-install scripts</dt>
					<dd class="min-w-0 break-words"><Button variant="link" class="phone:min-h-11 h-auto justify-start border-0 p-0 text-left text-base whitespace-normal underline {details.installed.scripts.state === 'failed' ? 'text-destructive' : 'text-foreground'}" onclick={onscripts}>{scriptsText(details.installed.scripts)}</Button></dd>
				</div>
			{/if}
			{#if networkLate(c)}
				{@render row('Boot order', NETWORK_FIRST)}
			{/if}
		</dl>
	</Card.Content>
{:else if status.state === 'failed'}
	<Card.Header>
		<Card.Title class="text-destructive text-xl">Installation failed</Card.Title>
		<Card.Description>{windows ? 'Start Unattended again.' : 'Press Enter at the machine to start again.'}</Card.Description>
	</Card.Header>
	<Card.Content class="break-words whitespace-pre-line">{status.text}</Card.Content>
{:else if form}
	<Card.Content>
		<!-- wide: two columns, read downwards -->
		<!-- one grid, so that rows beside each other are as high; the footer has a line of its own.
		     -mx-2: the lines and the hover of a row are wider than its text, as in the tables -->
		<ul class="-mx-2 gap-x-6 lg:grid lg:auto-cols-fr lg:grid-flow-col lg:grid-rows-[repeat(var(--rows),auto)]" style:--rows={half}>
			{#each Object.entries(lines) as [id, line], i (id)}
				{@const error = errorOf(id)}
				<li class={['relative border-b last:border-b-0', i === half - 1 && 'lg:border-b-0']}>
					<button
						type="button"
						aria-haspopup="dialog"
						data-refused={error ? '' : undefined}
						class="hover:bg-muted/50 focus-visible:ring-ring/50 flex h-full min-h-12 w-full touch-manipulation items-center gap-3 px-2 py-2 text-left outline-none focus-visible:ring-3 focus-visible:ring-inset"
						onclick={() => openLine(id)}
					>
						<span class="text-muted-foreground w-20 shrink-0 text-sm">{line.label}</span>
						<span class={['min-w-0 flex-1', line.secret && 'phone:pr-22 pr-15']}>
							<span class={['block break-words', line.secret && 'font-mono']}>{#if line.secret && !visible}{@render hidden()}{:else}{line.value}{/if}</span>
							{#if line.note}<span class="text-muted-foreground block text-sm break-words">{line.note}</span>{/if}
							{#if error}<span class="text-destructive block text-sm">{error}</span>{/if}
						</span>
						<ChevronRightIcon class="text-muted-foreground size-4 shrink-0" />
					</button>
					{#if line.secret}
						<span class="absolute inset-y-0 right-7 flex items-center"><PasswordButtons value={form.password} bind:shown={visible} /></span>
					{/if}
				</li>
			{/each}
		</ul>
	</Card.Content>
	<Card.Footer class="justify-end">
		{#if review && disk}
			<!-- the row of Install, as high: nothing moves, and Keep is where Install was -->
			<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
			<div bind:this={last} role="group" aria-labelledby="last-question" class="flex w-full items-center gap-2" onmousedown={(ev) => armed || ev.preventDefault()}>
				<p id="last-question" class="min-w-0 flex-1 text-sm leading-tight font-medium break-words sm:text-right {disk.has.length ? 'text-destructive' : ''}">{own && !own.disks.length ? 'Start Windows Setup' : `${disk.has.length ? 'Erase' : 'Install on'} ${disk.name}`} in {c.name || c.hostname || offer.machine || mac}?</p>
				<Button variant={disk.has.length ? 'destructive' : 'default'} size="lg" class="min-w-18 max-sm:h-12" disabled={!armed} loading={busy} onclick={() => send(true)}>{disk.has.length ? 'Erase' : 'Install'}</Button>
				<Button data-keep variant="outline" size="lg" class="min-w-18 max-sm:h-12" disabled={busy} onclick={() => armed && leaveQuestion()}>{disk.has.length ? 'Keep' : 'Back'}</Button>
			</div>
		{:else}
			<Button data-install size="lg" class="min-w-18 max-sm:h-12 w-full sm:w-auto" loading={busy && !asked} onclick={() => send(false)}>Install</Button>
		{/if}
	</Card.Footer>

	<Dialog.Root bind:open={() => !!asked, (on) => on || leave()}>
		<!-- in the middle of what the keyboard of a phone leaves free, or at its top when a list comes below the field -->
		<Dialog.Content
			class="{['zone', 'keyboard'].includes(asked) ? 'pointer-coarse:top-[calc(var(--free-top,0px)+0.5rem)] pointer-coarse:translate-y-0' : ''} transition-none top-[calc(var(--free-top,0px)+var(--free,100dvh)/2)] max-h-[calc(var(--free,100dvh)-1rem)] scroll-pt-2 scroll-pb-20 overflow-y-auto sm:max-w-md [@media(max-height:30rem)]:scroll-pb-14"
			style={free.style}
			onkeydown={(e) => {
				// Space picks, Enter is OK
				if (e.key !== 'Enter' || !['radio', 'checkbox'].includes(e.target.role)) return;
				e.preventDefault();
				question.requestSubmit();
			}}
			onOpenAutoFocus={(e) => {
				const field = question?.querySelector('#new-key') ?? question?.querySelector('input:not([type=hidden]), [role=radio][aria-checked=true], [role=radio], [role=checkbox]');
				if (!field) return;
				e.preventDefault();
				field.focus();
				field.select?.();
			}}
		>
			{#if asked}
				{@const line = lines[asked]}
				<form
					novalidate
					bind:this={question}
					class="grid min-w-0 gap-4 [@media(max-height:30rem)]:gap-2"
					onsubmit={(e) => {
						e.preventDefault();
						keep();
					}}
					ondragover={(e) => asked === 'keys' && e.preventDefault()}
					ondrop={(e) => {
						if (asked !== 'keys') return;
						e.preventDefault();
						if (e.dataTransfer.files.length) addFile(e.dataTransfer.files[0]);
						else addKey(e.dataTransfer.getData('text'));
					}}
				>
					<Dialog.Header>
						<Dialog.Title>{line.ask}</Dialog.Title>
						{#if line.hint}<Dialog.Description>{line.hint}</Dialog.Description>{/if}
					</Dialog.Header>
					{#if asked === 'system'}
						<RadioGroup.Root bind:value={draft.image} aria-label={line.ask} class="gap-0">
							{#each offer.systems as s (s.id)}
								<Field.Label for="system-{s.id}" class="-mx-2 min-h-11 w-auto gap-3 rounded-lg px-2 text-base font-normal"><RadioGroup.Item value={s.id} id="system-{s.id}" />{s.label}</Field.Label>
							{/each}
						</RadioGroup.Root>
						{@render problem('image')}
					{:else if asked === 'file'}
						<RadioGroup.Root bind:value={draft.file} aria-label={line.ask} class="gap-0">
							{#each [{ id: '', name: 'None' }, ...files] as f (f.id)}
								<Field.Label for="file-{f.id}" class="-mx-2 min-h-11 w-auto gap-3 rounded-lg px-2 text-base font-normal"><RadioGroup.Item value={f.id} id="file-{f.id}" />{f.name}</Field.Label>
							{/each}
						</RadioGroup.Root>
						{@render problem('file')}
					{:else if asked === 'disk'}
						<RadioGroup.Root bind:value={draft.disk} aria-label={line.ask}>
							{#each offer.disks as d (d.name)}
								<Field.Label for="disk-{d.name}">
									<Field.Field orientation="horizontal">
										<Field.Content class="min-w-0">
											<Field.Title>{d.name} · {gb(d.size)}</Field.Title>
											<Field.Description class="break-words whitespace-pre-line">
												{[d.model, d.serial && `Serial number ${d.serial}`, ...(d.has.length ? d.has : ['Empty'])].filter(Boolean).join('\n')}
											</Field.Description>
										</Field.Content>
										<RadioGroup.Item value={d.name} id="disk-{d.name}" aria-invalid={!!errors.disk} />
									</Field.Field>
								</Field.Label>
							{:else}
								<Field.Error>No disk found yet. If none shows up, set the SATA mode to AHCI (not RAID) in the firmware setup of the machine.</Field.Error>
							{/each}
						</RadioGroup.Root>
						{#if offer.disks.length}{@render problem('disk')}{/if}
					{:else if asked === 'name'}
						{@render text('hostname', line.ask)}
					{:else if asked === 'user'}
						{@render text('user', line.ask)}
					{:else if asked === 'password'}
						{@render text('password', line.ask, '', { type: 'password', revealable: true, savable: false, placeholder: offer.defaults.saved ? 'The saved one' : '' })}
					{:else if asked === 'keys'}
						{@const keys = keysOf(draft)}
						{#if keys.length}
							<Field.Group class="gap-3">
								{#each keys as k (k.fingerprint)}
									<Field.Field orientation="horizontal">
										<Checkbox
											id={k.fingerprint}
											aria-invalid={!!errors.keys}
											bind:checked={
												() => !draft.keysOff.includes(k.fingerprint),
												(on) => (draft.keysOff = on ? draft.keysOff.filter((f) => f !== k.fingerprint) : [...draft.keysOff, k.fingerprint])
											}
										/>
										<Field.Content class="min-w-0">
											<Field.Label for={k.fingerprint} class="max-w-full break-all">{k.name}</Field.Label>
											<Field.Description class="truncate font-mono text-xs" title={k.fingerprint}>{k.type.replace('ssh-', '')} {k.fingerprint}</Field.Description>
										</Field.Content>
									</Field.Field>
								{/each}
							</Field.Group>
						{/if}
						{@render problem('keys')}
						<Field.Field data-invalid={!!keyError}>
							<Field.Label for="new-key" class="sr-only">Paste a public key</Field.Label>
							<Input
								id="new-key"
								placeholder="Paste a public key"
								class="h-10 md:text-base"
								bind:value={pasted}
								aria-invalid={!!keyError}
								{...plain}
								oninput={() => (keyError = '')}
								onpaste={(e) => {
									const text = e.clipboardData.getData('text').trim();
									if (!text || pasted) return; // into what stands there
									e.preventDefault();
									addKey(text);
								}}
								onkeydown={(e) => {
									if (e.key !== 'Enter' || !pasted.trim()) return;
									e.preventDefault();
									addKey(pasted);
								}}
							/>
							{#if keyError}<Field.Error>{keyError}</Field.Error>{/if}
							<input type="file" accept=".pub,text/plain" hidden bind:this={keyFile} onchange={(e) => (addFile(e.target.files[0]), (e.target.value = ''))} />
							<Button variant="link" size="sm" class="phone:h-11 w-fit! px-0 underline" onclick={() => keyFile.click()}>Pick a .pub file</Button>
						</Field.Field>
					{:else if asked === 'network'}
						<ToggleGroup.Root type="single" variant="outline" class="w-full" aria-label={line.ask} bind:value={() => draft.network, (v) => v && (draft.network = v)}>
							<ToggleGroup.Item value="dhcp" class="h-10 flex-1">DHCP</ToggleGroup.Item>
							<ToggleGroup.Item value="static" class="h-10 flex-1">Fixed address</ToggleGroup.Item>
						</ToggleGroup.Root>
						{#if draft.network === 'static'}
							{@render text('address', 'Address', 'Like 192.168.1.20/24, and none that the router hands out.')}
							{@render text('gateway', 'Gateway', 'Can be empty.', { inputmode: 'decimal' })}
							{@render text('dns', 'DNS server', 'Can be empty.', { inputmode: 'decimal' })}
						{/if}
					{:else if asked === 'zone'}
						<SearchSelect items={offer.zones.map((z) => ({ value: z, label: z }))} value={draft.timezone} onpick={(z) => (draft.timezone = z)} aria-label={line.ask} aria-invalid={!!errors.timezone} />
						{@render problem('timezone')}
					{:else if asked === 'keyboard'}
						<SearchSelect items={keymaps} value={draft.keymap} onpick={(k) => (draft.keymap = k)} aria-label={line.ask} aria-invalid={!!errors.keymap} />
						{@render problem('keymap')}
					{:else if asked === 'scripts'}
						<Field.Group class="gap-3">
							{#each scripts as s (s.id)}
								<Field.Field orientation="horizontal">
									<Checkbox id={s.id} aria-invalid={!!errors.scripts} bind:checked={() => draft.scripts[s.id] ?? s.always, (on) => (draft.scripts[s.id] = on)} />
									<Field.Content class="min-w-0">
										<Field.Label for={s.id} class="max-w-full break-all">{s.name}</Field.Label>
										<Field.Description>{scriptTypes[s.type]}{s.always ? ' · always on' : ''}</Field.Description>
									</Field.Content>
								</Field.Field>
							{/each}
						</Field.Group>
						{@render problem('scripts')}
					{/if}
					<Dialog.Footer class="bg-popover sticky -bottom-4 [@media(max-height:30rem)]:p-2">
						<Button type="submit" size="lg" class="max-sm:h-12 sm:min-w-24" loading={busy}>OK</Button>
					</Dialog.Footer>
				</form>
			{/if}
		</Dialog.Content>
	</Dialog.Root>
{/if}
</div>
{/if}
