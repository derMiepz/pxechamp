<script>
	import * as Card from '#lib/components/ui/card/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as AlertDialog from '#lib/components/ui/alert-dialog/index.js';
	import { setMode, setTheme, theme, userPrefersMode } from 'mode-watcher';
	import { toast } from 'svelte-sonner';
	import { api, auth } from '#lib/api.js';
	import { peek, prefs, setPref, themes, weekStartsOn } from '#lib/prefs.svelte.js';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import Fold from '#lib/Fold.svelte';
	import ThemeSwatch from '#lib/ThemeSwatch.svelte';
	import Fingerprint from '#lib/Fingerprint.svelte';
	import SystemLog from '#lib/SystemLog.svelte';
	import TimePicker from '#lib/TimePicker.svelte';
	import Upgrade from '#lib/Upgrade.svelte';
	import { focusError, plain, submit } from '#lib/form.js';
	import { bytes, dateTime, formatDay, formatTime } from '#lib/format.js';
	import { data, run } from '#lib/store.svelte.js';
	import ArrowRightIcon from '@lucide/svelte/icons/arrow-right';
	import MonitorIcon from '@lucide/svelte/icons/monitor';
	import SunIcon from '@lucide/svelte/icons/sun';
	import MoonIcon from '@lucide/svelte/icons/moon';
	import LogOutIcon from '@lucide/svelte/icons/log-out';
	import UploadIcon from '@lucide/svelte/icons/upload';
	import RefreshIcon from '@lucide/svelte/icons/refresh-cw';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	// Browser = only this browser (localStorage: light/dark and the color theme are mode-watcher's,
	// dates and times prefs.svelte.js), Server = for everyone, About = how the server runs.

	// --- browser ---
	const modes = [
		{ value: 'system', label: 'System', icon: MonitorIcon },
		{ value: 'light', label: 'Light', icon: SunIcon },
		{ value: 'dark', label: 'Dark', icon: MoonIcon }
	];
	// the color theme: a hovered (or arrow-keyed) entry is shown right away, only on <html> and not
	// saved; picking one saves it (mode-watcher), closing without a pick goes back to the saved one
	const currentTheme = $derived(theme.current || 'default');
	const themeOf = (value) => themes.find((t) => t.value === value) ?? themes[0];
	const showTheme = (value) => (document.documentElement.dataset.theme = (peek.theme = value) === 'default' ? '' : value);
	// Weeb moves the page: the open list stays where it is, so no other theme gets under the mouse
	let themeButton = $state(null);
	let themeAnchor = $state(null);
	function themeList(open) {
		if (open) {
			const place = themeButton.getBoundingClientRect();
			themeAnchor = { getBoundingClientRect: () => place };
		} else {
			showTheme(currentTheme);
			peek.theme = null;
		}
	}
	const regionOptions = [
		{ value: 'auto', label: 'Auto' },
		{ value: 'de', label: 'DE' },
		{ value: 'uk', label: 'UK' },
		{ value: 'us', label: 'US' },
		{ value: 'iso', label: 'ISO' }
	];
	// preview of the chosen region: Nov 15 (day and month can't be mixed up), 14:30
	const example = new Date(2026, 10, 15, 14, 30);
	const preview = $derived.by(() => {
		prefs.region; // re-run on change
		return `${formatDay(example)}, ${formatTime(example)} · week starts ${weekStartsOn() === 0 ? 'Sunday' : 'Monday'}`;
	});

	// --- server: the settings for everyone, one Save ---
	let form = $state(null); // a copy of data.settings while editing; timeout as text
	const saved = $derived(data.settings);
	$effect(() => {
		if (saved && !form) form = { ...saved, menu_timeout: String(saved.menu_timeout), windows_port: String(saved.windows_port), interface: saved.interface || 'auto' };
	});
	const timeoutOK = $derived(/^\d+$/.test(form?.menu_timeout ?? '') && Number(form.menu_timeout) <= 3600);
	const portOK = $derived(/^\d+$/.test(form?.windows_port ?? '') && Number(form.windows_port) >= 1 && Number(form.windows_port) <= 65535);
	const dirty = $derived(
		!!form &&
			!!saved &&
			(form.update_time !== saved.update_time ||
				form.menu_timeout !== String(saved.menu_timeout) ||
				form.windows_port !== String(saved.windows_port) ||
				form.secure_boot !== saved.secure_boot ||
				form.linux_screen !== saved.linux_screen ||
				form.look_for_releases !== saved.look_for_releases ||
				form.web_address.trim() !== saved.web_address ||
				form.keep_logs !== saved.keep_logs ||
				form.interface !== (saved.interface || 'auto'))
	);
	const keepTimes = [[7, '7 days'], [30, '30 days'], [90, '90 days'], [0, 'For ever']];
	let deletingLogs = $state(false);
	let looking = $state(false);
	async function look() {
		looking = true;
		if (await run(() => api.post('/upgrade/look'))) {
			if (data.upgrade) scrollTo({ top: 0, behavior: 'smooth' }); // its card
			toast.success(data.upgrade ? `PXEChamp ${data.upgrade.version} is out` : 'You have the newest version');
		}
		looking = false;
	}
	let logOpen = $state(false); // of the server
	const net = $derived(data.about?.server.net);
	let savingServer = $state(false);
	let webError = $state(''); // what the server says about the address of the web UI
	async function saveServer(e) {
		e.preventDefault();
		savingServer = true;
		const body = { ...form, menu_timeout: Number(form.menu_timeout), windows_port: Number(form.windows_port), interface: form.interface === 'auto' ? '' : form.interface };
		const errors = await submit(() => api.put('/settings', body));
		webError = errors?.web_address ?? '';
		if (webError) focusError(e.target);
		// saved: a fresh copy of what the server has now; an error keeps the input
		if (!errors && (await run(() => {}, 'Saved'))) form = null;
		savingServer = false;
	}

	// --- splash pictures ---
	let fileInput = $state(null);
	let uploading = $state(false);
	let confirmDelete = $state(null);
	// the server refuses to turn off the last one, run() shows why
	const setPicture = (name, on) => run(() => api.put(`/splash/${encodeURIComponent(name)}`, { on }));
	const onlyOn = (name) => data.splash.every((p) => p.on === (p.name === name));
	async function uploadPictures(e) {
		uploading = true;
		for (const f of e.target.files) await run(() => api.upload('/splash', f), `${f.name} added`);
		e.target.value = '';
		uploading = false;
	}
	const deletePicture = (name) => {
		confirmDelete = null;
		run(() => api.del(`/splash/${encodeURIComponent(name)}`), `${name} deleted`);
	};

	// --- password ---
	let pw = $state({ current: '', password: '', again: '' });
	let pwError = $state('');
	let saving = $state(false);
	const pwFilled = $derived(!!(pw.current && pw.password && pw.again));

	async function savePassword(e) {
		e.preventDefault();
		if (pw.password !== pw.again) pwError = 'The new passwords differ';
		if (pwError) return;
		saving = true;
		try {
			await api.put('/password', { current: pw.current, password: pw.password });
			pw = { current: '', password: '', again: '' };
			toast.success('Password changed');
		} catch (err) {
			if (err.status !== 401) pwError = err.message;
		} finally {
			saving = false;
		}
	}

	// this browser's login
	let loggingOut = $state(false);
	async function logout() {
		loggingOut = true;
		try {
			await api.post('/logout');
			auth.onUnauthorized(); // the login shows, the event stream ends
		} catch (err) {
			toast.error(err.message);
		} finally {
			loggingOut = false;
		}
	}

	// --- about this server ---
	const srv = $derived(data.about?.server);
	const build = $derived(data.about?.build);
	// the System card: collapsed by default (remembered per browser), it's only for looking things up
	let systemToggled = $state(null); // null = not clicked on this visit
	const systemOpen = $derived(systemToggled ?? prefs.systemOpen);
</script>

<svelte:head><title>Settings · PXEChamp</title></svelte:head>

<!-- one row per setting: title and hint on the left, the control on the right (stacked on
     narrow screens) -->
{#snippet row(id, title, hint, control, error = '', arg = undefined)}
	<div class="flex flex-col gap-3 py-4 first:pt-0 last:pb-0 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
		<div class="grid gap-1">
			<div class="flex items-center">
				{#if id}
					<Label for={id}>{title}</Label>
				{:else}
					<p class="text-sm leading-none font-medium">{title}</p>
				{/if}
			</div>
			{#if error || hint}<p class="text-sm {error ? 'text-destructive' : 'text-muted-foreground'}">{error || hint}</p>{/if}
		</div>
		<div class="shrink-0">{@render control(arg)}</div>
	</div>
{/snippet}

{#snippet modeControl()}
	<!-- a click on the selected one would clear it: the setter ignores "", so it stays selected -->
	<ToggleGroup.Root
		type="single"
		variant="outline"
		size="sm"
		bind:value={() => userPrefersMode.current ?? 'system', (v) => v && setMode(v)}
	>
		{#each modes as m (m.value)}
			<ToggleGroup.Item value={m.value} class="px-3 text-xs"><m.icon /> {m.label}</ToggleGroup.Item>
		{/each}
	</ToggleGroup.Root>
{/snippet}

{#snippet themeControl()}
	<Select.Root
		type="single"
		value={currentTheme}
		onValueChange={(v) => v && setTheme(v === 'default' ? '' : v)}
		onOpenChange={themeList}
	>
		<Select.Trigger bind:ref={themeButton} size="sm" class="w-40 text-xs" aria-label="Theme">
			{@const t = themeOf(currentTheme)}
			<span class="flex items-center gap-2"><ThemeSwatch theme={t} /> {t.label}</span>
		</Select.Trigger>
		<Select.Content align="end" customAnchor={themeAnchor}>
			{#each themes as t (t.value)}
				<Select.Item value={t.value} label={t.label} class="text-xs" onHighlight={() => showTheme(t.value)}>
					<ThemeSwatch theme={t} />
					{t.label}
				</Select.Item>
			{/each}
		</Select.Content>
	</Select.Root>
{/snippet}

{#snippet region()}
	<ToggleGroup.Root
		type="single"
		variant="outline"
		size="sm"
		bind:value={() => prefs.region, (v) => v && setPref('region', v)}
	>
		{#each regionOptions as r (r.value)}
			<ToggleGroup.Item value={r.value} class="px-3 text-xs">{r.label}</ToggleGroup.Item>
		{/each}
	</ToggleGroup.Root>
{/snippet}

<Upgrade />

<Card.Root>
	<Card.Header>
		<Card.Title>Browser</Card.Title>
		<Card.Description>Only for this browser.</Card.Description>
	</Card.Header>
	<Card.Content class="divide-y">
		{@render row('', 'Mode', '', modeControl)}
		{@render row('', 'Theme', '', themeControl)}
		{@render row('', 'Date & time', preview, region)}
		{@render row('', 'Signed in', '', logoutButton)}
	</Card.Content>
</Card.Root>

{#snippet pwInput(key)}
	<Input
		id={key}
		type="password"
		revealable
		class="sm:w-56"
		autocomplete={key === 'current' ? 'current-password' : 'new-password'}
		bind:value={pw[key]}
		aria-invalid={!!pwError && key !== 'current'}
	/>
{/snippet}
{#snippet logoutButton()}
	<Button variant="outline" loading={loggingOut} onclick={logout}><LogOutIcon /> Log out</Button>
{/snippet}

{#snippet timeControl()}
	<TimePicker id="update-time" class="w-32" bind:value={form.update_time} />
{/snippet}
{#snippet timeoutControl()}
	<Input id="menu-timeout" inputmode="numeric" class="w-32" bind:value={form.menu_timeout} aria-invalid={!timeoutOK} />
{/snippet}
{#snippet webAddressControl()}
	<Input
		id="web-address"
		type="url"
		class="sm:w-72"
		placeholder={srv.base}
		{...plain}
		bind:value={form.web_address}
		oninput={() => (webError = '')}
		aria-invalid={!!webError}
	/>
{/snippet}
{#snippet portControl()}
	<Input id="windows-port" inputmode="numeric" class="w-32" bind:value={form.windows_port} aria-invalid={!portOK} />
{/snippet}
{#snippet secureBootControl()}
	<Switch id="secure-boot" bind:checked={form.secure_boot} />
{/snippet}
{#snippet linuxScreenControl()}
	<Switch id="linux-screen" bind:checked={form.linux_screen} />
{/snippet}
{#snippet keepLogsControl()}
	<Select.Root type="single" bind:value={() => String(form.keep_logs), (v) => (form.keep_logs = Number(v))}>
		<Select.Trigger id="keep-logs" class="w-32">{keepTimes.find(([days]) => days === form.keep_logs)?.[1]}</Select.Trigger>
		<Select.Content align="end">
			{#each keepTimes as [days, label] (days)}<Select.Item value={String(days)} {label}>{label}</Select.Item>{/each}
		</Select.Content>
	</Select.Root>
{/snippet}
{#snippet deleteLogsControl()}
	<Button variant="outline" onclick={() => (deletingLogs = true)}><TrashIcon /> Delete all logs</Button>
{/snippet}
{#snippet releasesControl()}
	<div class="flex items-center gap-4">
		<Button variant="outline" loading={looking} onclick={look}><RefreshIcon /> Look now</Button>
		<Switch id="look-for-releases" bind:checked={form.look_for_releases} />
	</div>
{/snippet}
{#snippet tokensControl()}
	<Button variant="outline" href="/docs?tab=tokens">Manage tokens <ArrowRightIcon /></Button>
{/snippet}
{#snippet secureBootKey()}
	<Fingerprint />
{/snippet}
{#snippet interfaceControl()}
	<Select.Root type="single" bind:value={form.interface}>
		<Select.Trigger id="interface" class="w-56">
			{form.interface === 'auto' ? 'Automatic' : form.interface}
			{#if net && (form.interface === 'auto' ? net.source !== 'setting' : form.interface === net.interface)}
				<span class="text-muted-foreground">· {net.ip}</span>
			{/if}
		</Select.Trigger>
		<Select.Content align="end">
			<Select.Item value="auto" label="Automatic">Automatic <span class="text-muted-foreground">· the default route</span></Select.Item>
			{#each data.about.server.interfaces as i (i)}<Select.Item value={i} label={i}>{i}</Select.Item>{/each}
		</Select.Content>
	</Select.Root>
{/snippet}

<ConfirmDialog bind:open={deletingLogs} title="Delete the logs of all machines?" onconfirm={() => run(() => api.del('/logs'), 'Logs deleted')}>
	Each machine still shows what it started last.
</ConfirmDialog>

{#if form}
	<Card.Root>
		<Card.Header>
			<Card.Title>Server</Card.Title>
			<Card.Description>For everyone.</Card.Description>
		</Card.Header>
		<form class="contents" novalidate onsubmit={saveServer}>
			<Card.Content class="divide-y">
				{@render row('update-time', 'Update time', 'All images are updated daily at this time.', timeControl)}
				{@render row('menu-timeout', 'Menu timeout', 'Seconds until the local disk boots, 0 waits.', timeoutControl, timeoutOK ? '' : '0 to 3600 seconds')}
				<!-- set with --interface: only the System card shows it -->
				{#if net?.source !== 'flag'}
					{@render row('interface', 'Interface', 'The network of your machines.', interfaceControl)}
				{/if}
				{@render row('web-address', 'Address of the web UI', 'For the QR codes, when the web UI is behind a proxy.', webAddressControl, webError)}
				{@render row('linux-screen', 'Screen of Linux and Windows Setup', 'See and control them in the browser.', linuxScreenControl)}
				{@render row(
					'secure-boot',
					'Secure Boot',
					'Turn off only if a machine does not reach the menu.',
					secureBootControl
				)}
				{#if data.secureBootKey}
					{@render row('', 'Secure Boot key', 'Compare it when you enroll the key at a machine.', secureBootKey)}
				{/if}
				{@render row(
					'windows-port',
					'Windows share port',
					'Port of the share for Windows Setup.',
					portControl,
					portOK ? '' : '1 to 65535'
				)}
				{@render row('keep-logs', 'Keep logs for', 'What your machines did at each start. 20 MiB at most, then the oldest go.', keepLogsControl)}
				{@render row('', 'Logs', `${bytes(data.about.logs)} now.`, deleteLogsControl)}
				{@render row('look-for-releases', 'Look for new versions of PXEChamp', 'Once a day at GitHub.', releasesControl)}
				{@render row('', 'API tokens', 'For scripts and Home Assistant.', tokensControl)}
			</Card.Content>
			<Card.Footer class="justify-end">
				<Button type="submit" disabled={!dirty || !timeoutOK || !portOK || !form.update_time} loading={savingServer}>Save</Button>
			</Card.Footer>
		</form>
	</Card.Root>
{/if}

<Card.Root>
	<Card.Header>
		<Card.Title>Splash pictures</Card.Title>
		<Card.Description>Click a picture to turn it on or off. PNG, 1024&nbsp;×&nbsp;768.</Card.Description>
		<Card.Action>
			<input type="file" accept="image/png" multiple hidden bind:this={fileInput} onchange={uploadPictures} />
			<Button variant="outline" loading={uploading} onclick={() => fileInput.click()}><UploadIcon /> Add picture</Button>
		</Card.Action>
	</Card.Header>
	<Card.Content>
		<div class="grid grid-cols-2 gap-4 sm:grid-cols-3">
			{#each data.splash as p (p.name)}
				<figure class="grid content-start gap-2">
					<label class="relative block cursor-pointer">
						<img
							src="/api/splash/{encodeURIComponent(p.name)}"
							alt=""
							class="bg-muted aspect-[4/3] w-full rounded-md object-cover {p.on ? 'ring-primary ring-2' : 'ring-foreground/10 opacity-60 ring-1'}"
						/>
						<Checkbox
							bind:checked={() => p.on, (on) => setPicture(p.name, on)}
							aria-label="Show {p.name}"
							class="bg-background dark:bg-background ring-background absolute top-2 left-2 size-5 ring-2"
						/>
					</label>
					<figcaption class="flex items-center justify-between gap-2 text-sm">
						<span class="grid min-w-0">
							<span class="truncate font-medium" title={p.name}>{p.name}</span>
							<span class="text-muted-foreground text-xs">{p.width} × {p.height} · {bytes(p.size)}</span>
						</span>
						{#if p.built_in}
							<Badge variant="secondary">Built-in</Badge>
						{:else}
							<Button variant="ghost" size="icon-sm" title="Delete" aria-label="Delete {p.name}" onclick={() => (confirmDelete = p.name)}>
								<TrashIcon />
							</Button>
						{/if}
					</figcaption>
				</figure>
			{/each}
		</div>
	</Card.Content>
</Card.Root>

<AlertDialog.Root bind:open={() => !!confirmDelete, (o) => !o && (confirmDelete = null)}>
	<AlertDialog.Content>
		<AlertDialog.Header>
			<AlertDialog.Title>Delete {confirmDelete}?</AlertDialog.Title>
			<AlertDialog.Description>
				{onlyOn(confirmDelete) ? 'The file is deleted from the server, and Midnight shows instead.' : 'The file is deleted from the server.'}
			</AlertDialog.Description>
		</AlertDialog.Header>
		<AlertDialog.Footer>
			<AlertDialog.Cancel>Keep</AlertDialog.Cancel>
			<AlertDialog.Action variant="destructive" onclick={() => deletePicture(confirmDelete)}><TrashIcon /> Delete</AlertDialog.Action>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>

<Card.Root>
	<Card.Header>
		<Card.Title>Password</Card.Title>
	</Card.Header>
	<!-- contents: the form adds no box, so the card spaces content and footer as usual -->
	<form class="contents" novalidate onsubmit={savePassword} oninput={() => (pwError = '')}>
		<input type="text" name="username" autocomplete="username" value="admin" hidden />
		<Card.Content class="divide-y">
			{@render row('current', 'Current password', '', pwInput, '', 'current')}
			{@render row('password', 'New password', 'Logs out every other browser.', pwInput, pwError, 'password')}
			{@render row('again', 'New password again', '', pwInput, '', 'again')}
		</Card.Content>
		<Card.Footer class="justify-end">
			<Button type="submit" disabled={!pwFilled} loading={saving}>Change password</Button>
		</Card.Footer>
	</form>
</Card.Root>

{#snippet value(text, tooltip = undefined)}
	<!-- long ones (a path) wrap instead of pushing out of the card -->
	<span class="block font-mono text-sm break-all sm:max-w-[min(28rem,45vw)] sm:text-right" title={tooltip}>{text}</span>
{/snippet}
{#snippet interfaceValue()}{@render value(`${srv.net.interface} · ${srv.net.ip}`)}{/snippet}
{#snippet pxeValue()}{@render value(srv.pxe ? 'On' : 'Off')}{/snippet}
{#snippet listenValue()}{@render value(srv.listen)}{/snippet}
{#snippet dataValue()}{@render value(srv.data)}{/snippet}
{#snippet buildValue()}{@render value(build.commit + (build.dev ? ' (dev)' : ''), build.version)}{/snippet}
{#snippet licencesValue()}<a href="/THIRD-PARTY.txt" target="_blank" class="hover:text-link inline-block py-2 text-sm underline underline-offset-4">Licence texts</a>{/snippet}

{#if srv}
	<Card.Root>
		<Fold title="Server log" description="Since PXEChamp was started, 500 lines at most." open={logOpen} onchange={(open) => (logOpen = open)} triggerClass="px-(--card-spacing)">
			<Card.Content class="pt-(--card-spacing)">
				<SystemLog url="/api/log" name="pxechamp" label="Server log" noAnswer="PXEChamp did not answer." bad={/ level=(WARN|ERROR) /} />
			</Card.Content>
		</Fold>
	</Card.Root>
	<Card.Root>
		<Fold
			title="System"
			description="How this server runs, read only."
			open={systemOpen}
			onchange={(open) => setPref('systemOpen', (systemToggled = open))}
			triggerClass="px-(--card-spacing)"
		>
			<Card.Content class="divide-y pt-(--card-spacing)">
				{@render row(
					'',
					'Interface',
					{ flag: 'Set with --interface.', setting: 'Set above, under Server.', route: 'From the default route.' }[srv.net.source],
					interfaceValue
				)}
				{@render row(
					'',
					'ProxyDHCP and TFTP',
					srv.pxe ? '' : 'Dev builds need --interface.',
					pxeValue
				)}
				{@render row('', 'Listen address', 'Set with --listen.', listenValue)}
				{@render row(
					'',
					'Data directory',
					data.about.total ? `${bytes(data.about.free)} free of ${bytes(data.about.total)}, set with --data.` : 'Set with --data.',
					dataValue
				)}
				{@render row('', 'Build', build.time ? `Built ${dateTime(build.time)}` : 'Build time unknown', buildValue)}
				{@render row('', 'Licences', 'Free software, GPL version 3.', licencesValue)}
			</Card.Content>
		</Fold>
	</Card.Root>
{/if}
