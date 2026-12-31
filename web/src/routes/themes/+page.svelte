<script>
	// Theme test page, only in dev builds (-tags dev): every element PXEChamp uses, with made-up
	// data, and a switcher on top to flip through the themes (← / → keys) and light/dark (D).
	// The switcher is the real setting (mode-watcher), like the one on the settings page.
	import { onMount } from 'svelte';
	import { mode, setMode, setTheme, theme, userPrefersMode } from 'mode-watcher';
	import { toast } from 'svelte-sonner';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { Separator } from '#lib/components/ui/separator/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { themes } from '#lib/prefs.svelte.js';
	import SearchSelect from '#lib/SearchSelect.svelte';
	import ThemeSwatch from '#lib/ThemeSwatch.svelte';
	import TimePicker from '#lib/TimePicker.svelte';
	import AddImage from '#lib/AddImage.svelte';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import ImageTable from '#lib/ImageTable.svelte';
	import { data } from '#lib/store.svelte.js';
	import { bytes } from '#lib/format.js';
	import MonitorIcon from '@lucide/svelte/icons/monitor';
	import SunIcon from '@lucide/svelte/icons/sun';
	import MoonIcon from '@lucide/svelte/icons/moon';
	import ChevronLeftIcon from '@lucide/svelte/icons/chevron-left';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import ListIcon from '@lucide/svelte/icons/list';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import RefreshIcon from '@lucide/svelte/icons/refresh-cw';
	import SettingsIcon from '@lucide/svelte/icons/settings';
	import TrashIcon from '@lucide/svelte/icons/trash-2';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';
	import CircleCheckIcon from '@lucide/svelte/icons/circle-check';
	import OctagonAlertIcon from '@lucide/svelte/icons/octagon-alert';

	// --- switcher ---
	const current = $derived(theme.current || 'default');
	const index = $derived(Math.max(0, themes.findIndex((t) => t.value === current)));
	const pick = (value) => setTheme(value === 'default' ? '' : value);
	const step = (by) => pick(themes[(index + by + themes.length) % themes.length].value);
	const modes = [
		{ value: 'system', label: 'System', icon: MonitorIcon },
		{ value: 'light', label: 'Light', icon: SunIcon },
		{ value: 'dark', label: 'Dark', icon: MoonIcon }
	];

	function onkeydown(e) {
		// not while typing or in an open menu
		if (e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey) return;
		if (e.target.closest('input, textarea, [role="listbox"], [role="dialog"], [contenteditable]')) return;
		if (e.key === 'ArrowLeft') step(-1);
		else if (e.key === 'ArrowRight') step(1);
		else if (e.key === 'd' || e.key === 'D') setMode(mode.current === 'dark' ? 'light' : 'dark');
		else return;
		e.preventDefault();
	}

	// --- color tokens: the computed color and, for text colors, the contrast on a card ---
	const tokens = [
		['background', 'foreground'],
		['card', 'card-foreground'],
		['popover', 'popover-foreground'],
		['primary', 'primary-foreground'],
		['secondary', 'secondary-foreground'],
		['muted', 'muted-foreground'],
		['accent', 'accent-foreground'],
		['destructive'],
		['link'],
		['warning'],
		['success'],
		['border'],
		['input'],
		['ring'],
		['chart-1'],
		['chart-2'],
		['chart-3'],
		['chart-4'],
		['chart-5']
	];
	// text on a card: these are checked against 4.5:1 (normal text) and 3:1 (icons, large text)
	const textOn = ['foreground', 'card-foreground', 'muted-foreground', 'primary', 'link', 'destructive', 'warning', 'success'];

	let measured = $state({}); // token -> { hex, contrast }
	// any CSS color (oklch, with alpha …) to rgb: painted onto the card color on a 1px canvas
	function measure() {
		const css = getComputedStyle(document.documentElement);
		const ctx = Object.assign(document.createElement('canvas'), { width: 1, height: 1 }).getContext('2d', {
			willReadFrequently: true
		});
		const rgb = (color, under) => {
			ctx.clearRect(0, 0, 1, 1);
			if (under) {
				ctx.fillStyle = under;
				ctx.fillRect(0, 0, 1, 1);
			}
			ctx.fillStyle = color;
			ctx.fillRect(0, 0, 1, 1);
			return [...ctx.getImageData(0, 0, 1, 1).data.slice(0, 3)];
		};
		const lum = (c) =>
			c
				.map((v) => v / 255)
				.map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))
				.reduce((s, v, i) => s + v * [0.2126, 0.7152, 0.0722][i], 0);
		const card = css.getPropertyValue('--card').trim();
		const cardRGB = rgb(card);
		const out = {};
		for (const name of tokens.flat()) {
			const value = css.getPropertyValue(`--${name}`).trim();
			const c = rgb(value, card);
			const [a, b] = [lum(c), lum(cardRGB)];
			out[name] = {
				hex: '#' + c.map((v) => v.toString(16).padStart(2, '0')).join(''),
				contrast: (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05)
			};
		}
		measured = out;
	}
	// again whenever the theme or the mode changes (data-theme / class on <html>)
	onMount(() => {
		measure();
		const obs = new MutationObserver(() => requestAnimationFrame(measure));
		obs.observe(document.documentElement, { attributes: true, attributeFilter: ['class', 'data-theme'] });
		return () => obs.disconnect();
	});
	const grade = (c) => (c >= 4.5 ? 'AA' : c >= 3 ? 'AA large' : 'low');

	// --- made-up images (as /api/v1/images has them) ---
	const at = (min) => new Date(Date.now() - min * 60_000).toISOString();
	const GB = 1024 ** 3, MB = 1024 ** 2;
	let entries = $state([
		{ id: 'debian-trixie', name: 'Debian Trixie', tags: ['linux'], enabled: true, version: '13.8', size: 52 * MB, installed_at: at(4400), checked_at: at(30), status: 'ok' },
		{ id: 'proxmox', name: 'Proxmox VE', tags: ['linux', 'server'], enabled: true, version: '9.0', size: 1.8 * GB, installed_at: at(4400), checked_at: at(30), status: 'queued' },
		{ id: 'cachyos', name: 'CachyOS', enabled: true, version: '', status: 'pending' },
		{ id: 'systemrescue', name: 'SystemRescue', category: 'rescue', tags: ['linux', 'live'], enabled: true, version: '12.01', size: 1.1 * GB, installed_at: at(4400), status: 'updating', progress: { phase: 'downloading', done: 0.7 * GB, total: 1.1 * GB } },
		{ id: 'clonezilla', name: 'Clonezilla', category: 'rescue', enabled: true, version: '3.2.2-15', size: 480 * MB, installed_at: at(4400), checked_at: at(600), status: 'failed', error: 'resolve: no release asset matches /amd64\\.zip$/' },
		{ id: 'netbootxyz', name: 'netboot.xyz', category: 'tools', enabled: false, version: '', status: 'off' },
		{ id: 'windows-11-pro', name: 'Windows 11 Pro', enabled: false, version: '', status: 'off', download_size: 6.6e9, note: 'needs UEFI, TPM 2.0 and your own licence' }
	].map((e) => ({ category: 'install', downloads: true, kernel: true, ...e })));

	// the dialogs of the images
	let removing = $state(false);
	let adding = $state(false);

	// --- form controls ---
	let updateTime = $state('04:00');
	let nextBoot = $state('systemrescue');
	let timeout = $state('5');
	let autoUpdate = $state(true);
	let toggle = $state('de');
</script>

<svelte:head><title>Themes · PXEChamp</title></svelte:head>
<svelte:window {onkeydown} />

{#snippet section(title, description, body)}
	<Card.Root>
		<Card.Header>
			<Card.Title>{title}</Card.Title>
			{#if description}<Card.Description>{description}</Card.Description>{/if}
		</Card.Header>
		<Card.Content>{@render body()}</Card.Content>
	</Card.Root>
{/snippet}

<!-- one row per setting, like the settings page -->
{#snippet row(id, title, hint, control)}
	<div class="flex flex-col gap-3 py-4 first:pt-0 last:pb-0 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
		<div class="grid gap-1">
			{#if id}<Label for={id}>{title}</Label>{:else}<p class="text-sm leading-none font-medium">{title}</p>{/if}
			<p class="text-muted-foreground text-sm">{hint}</p>
		</div>
		<div class="shrink-0">{@render control()}</div>
	</div>
{/snippet}

{#if data.about && !data.about.build.dev}
	<Empty.Root>
		<Empty.Header>
			<Empty.Title>Only in dev builds</Empty.Title>
			<Empty.Description>The theme test page is there with <code>-tags dev</code> (scripts/watch.sh).</Empty.Description>
		</Empty.Header>
	</Empty.Root>
{:else if data.about}
	<!-- the switcher: stays on top while scrolling -->
	<div class="bg-background/90 sticky top-0 z-10 -mx-6 flex flex-wrap items-center gap-2 border-b px-6 py-3 backdrop-blur">
		<Button variant="outline" size="icon-sm" title="Previous theme (←)" aria-label="Previous theme" onclick={() => step(-1)}>
			<ChevronLeftIcon />
		</Button>
		<Select.Root type="single" value={current} onValueChange={(v) => v && pick(v)}>
			<Select.Trigger size="sm" class="w-44 text-xs" aria-label="Theme">
				<span class="flex items-center gap-2"><ThemeSwatch theme={themes[index]} /> {themes[index].label}</span>
			</Select.Trigger>
			<Select.Content>
				{#each themes as t (t.value)}
					<Select.Item value={t.value} label={t.label} class="text-xs"><ThemeSwatch theme={t} /> {t.label}</Select.Item>
				{/each}
			</Select.Content>
		</Select.Root>
		<Button variant="outline" size="icon-sm" title="Next theme (→)" aria-label="Next theme" onclick={() => step(1)}>
			<ChevronRightIcon />
		</Button>
		<ToggleGroup.Root
			type="single"
			variant="outline"
			size="sm"
			bind:value={() => userPrefersMode.current, (v) => v && setMode(v)}
		>
			{#each modes as m (m.value)}
				<ToggleGroup.Item value={m.value} title={m.label} aria-label={m.label} class="px-2.5"><m.icon /></ToggleGroup.Item>
			{/each}
		</ToggleGroup.Root>
		<span class="text-muted-foreground ml-auto text-xs max-sm:hidden">← → theme · D light/dark</span>
	</div>

	<!-- all themes at once: a click picks one -->
	<div class="flex flex-wrap gap-2">
		{#each themes as t (t.value)}
			<Button variant={t.value === current ? 'secondary' : 'ghost'} size="sm" onclick={() => pick(t.value)}>
				<ThemeSwatch theme={t} />
				{t.label}
			</Button>
		{/each}
	</div>

	{#snippet colors()}
		<div class="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
			{#each tokens as [name, fg] (name)}
				{@const m = measured[name]}
				<div class="flex items-center gap-3 rounded-md border p-2">
					<span
						class="flex size-10 shrink-0 items-center justify-center rounded-md text-sm font-semibold ring-1 ring-foreground/10"
						style:background="var(--{name})"
						style:color={fg ? `var(--${fg})` : undefined}>{fg ? 'Aa' : ''}</span
					>
					<div class="grid min-w-0 gap-0.5 text-xs">
						<span class="truncate font-medium">--{name}</span>
						<span class="text-muted-foreground font-mono">{m?.hex ?? ''}</span>
					</div>
					{#if m && textOn.includes(name)}
						<span
							class="ml-auto shrink-0 text-xs tabular-nums {m.contrast < 3 ? 'text-destructive' : m.contrast < 4.5 ? 'text-warning' : 'text-muted-foreground'}"
							title="Contrast as text on a card (AA: 4.5:1, icons and large text: 3:1)"
							>{m.contrast.toFixed(1)}:1 {grade(m.contrast)}</span
						>
					{/if}
				</div>
			{/each}
		</div>
		<p class="text-muted-foreground mt-3 text-xs">
			Contrast: text colors on <code>--card</code>, measured in this browser. See-through colors are painted onto the card first.
		</p>
	{/snippet}
	{@render section('Colors', 'Every CSS variable of the theme', colors)}

	{#snippet text()}
		<div class="grid gap-2">
			<p class="text-2xl font-semibold">Heading 2xl · 1 337</p>
			<p class="text-xl font-semibold">Heading xl</p>
			<p>Body text: the quick brown fox boots SystemRescue from the network.</p>
			<p class="text-muted-foreground text-sm">Muted text, hints under settings.</p>
			<p class="text-xs">Extra small, the version and size under the name of an image.</p>
			<p class="text-sm">
				Status: <span class="text-destructive">failed</span> · <span class="text-warning">not downloaded</span> ·
				<span class="text-success">up to date</span> · <span class="text-muted-foreground">checked 2 min ago</span>
			</p>
			<p class="text-sm">
				Links: <a href="/themes" class="text-link underline-offset-4 hover:underline">a plain link</a> ·
				<code class="bg-muted rounded px-1 py-0.5 text-xs">pxechamp serve --interface eth0</code>
			</p>
			<p class="text-muted-foreground font-mono text-xs">/var/lib/pxechamp/entries/systemrescue/12.01 (path)</p>
		</div>
	{/snippet}
	{@render section('Text', '', text)}

	{#snippet buttons()}
		<div class="grid gap-4">
			{#each ['default', 'outline', 'secondary', 'ghost', 'destructive', 'link'] as variant (variant)}
				<div class="flex flex-wrap items-center gap-2">
					<span class="text-muted-foreground w-20 text-xs">{variant}</span>
					<Button {variant}><RefreshIcon /> Update all</Button>
					<Button {variant} size="sm">Small</Button>
					<Button {variant} size="icon" aria-label="Settings"><SettingsIcon /></Button>
					<Button {variant} size="icon-sm" aria-label="Update now"><RefreshIcon /></Button>
					<Button {variant} disabled>Disabled</Button>
					<Button {variant} loading>Loading</Button>
				</div>
			{/each}
			<div class="flex flex-wrap items-center gap-2">
				<span class="text-muted-foreground w-20 text-xs">confirm</span>
				<span class="mr-1 text-sm font-medium">Delete splash.png?</span>
				<Button variant="outline">Keep</Button>
				<Button variant="destructive"><TrashIcon /> Delete</Button>
			</div>
		</div>
	{/snippet}
	{@render section('Buttons', 'Variants × sizes, disabled and loading', buttons)}

	{#snippet badges()}
		<div class="flex flex-wrap items-center gap-2">
			<Badge>default</Badge>
			<Badge variant="secondary">secondary</Badge>
			<Badge variant="outline">outline</Badge>
			<Badge variant="destructive">destructive</Badge>
			<Badge variant="ghost">ghost</Badge>
			<Badge class="border-transparent bg-[#e8b020] text-[#1a1408]">DEV</Badge>
			<Separator orientation="vertical" class="mx-1 h-5" />
			<Spinner /> <span class="text-muted-foreground text-sm">Spinner</span>
		</div>
	{/snippet}
	{@render section('Badges & spinner', 'Variants, the DEV badge', badges)}

	{#snippet status()}
		<div class="grid gap-4">
			<div class="border-warning/50 bg-warning/10 flex items-start gap-2 rounded-lg border px-3 py-2 text-sm">
				<TriangleAlertIcon class="text-warning mt-0.5 size-4 shrink-0" />
				<span>Only 1.2 GB free: the next SystemRescue download may not fit (warning box).</span>
			</div>
			<p class="text-muted-foreground flex items-center gap-2 px-1 text-sm">
				<CircleCheckIcon class="text-success size-4 shrink-0" />
				All good: every image is up to date (the quiet "all ok" line).
			</p>
			<div class="flex flex-wrap items-center gap-3 text-sm">
				Tooltips:
				<Tooltip.Root>
					<Tooltip.Trigger class="text-destructive inline-flex" aria-label="Failed">
						<OctagonAlertIcon class="size-4" />
					</Tooltip.Trigger>
					<Tooltip.Content class="max-w-sm">Update failed 10 h ago: the release has no amd64 zip.</Tooltip.Content>
				</Tooltip.Root>
				<span title="A native title tooltip" class="text-muted-foreground underline decoration-dotted">title=</span>
			</div>
			<div class="flex flex-wrap gap-2">
				<Button variant="outline" size="sm" onclick={() => toast.success('SystemRescue 12.02 downloaded')}>toast.success</Button>
				<Button variant="outline" size="sm" onclick={() => toast.warning('Nothing to update')}
					>toast.warning</Button
				>
				<Button variant="outline" size="sm" onclick={() => toast.error('Clonezilla: update failed', { description: 'resolve: no release asset matches' })}>toast.error</Button>
				<Button variant="outline" size="sm" onclick={() => toast('Plain toast')}>toast</Button>
			</div>
		</div>
	{/snippet}
	{@render section('Status', 'Warnings, the all-good line, tooltips and toasts', status)}

	<Card.Root>
		<Card.Header>
			<Card.Title>Images</Card.Title>
			<Card.Description>{bytes(23.4 * GB)} free of {bytes(58 * GB)}</Card.Description>
			<Card.Action class="flex gap-2">
				<Button variant="outline"><RefreshIcon /> Update all</Button>
				<Button onclick={() => (adding = true)}><PlusIcon /> Add image</Button>
			</Card.Action>
		</Card.Header>
		<Card.Content>
			<ImageTable groups={Object.entries(Object.groupBy(entries.filter((e) => e.enabled), (e) => e.category))} now={Date.now()} />
		</Card.Content>
	</Card.Root>

	<!-- as on the page of an image -->
	<Card.Root>
		<Card.Header>
			<Card.Title class="text-xl">Debian Trixie</Card.Title>
			<Card.Description>Install · linux · server</Card.Description>
			<Card.Action class="flex items-center gap-2">
				<Button><RefreshIcon /> Update now</Button>
				<Button variant="ghost" size="icon-sm" class="phone:size-11" aria-label="Delete Debian Trixie" title="Delete" onclick={() => (removing = true)}><TrashIcon /></Button>
			</Card.Action>
		</Card.Header>
	</Card.Root>

	{#snippet timeControl()}
		<TimePicker id="t-time" class="w-32" bind:value={updateTime} />
	{/snippet}
	{#snippet nextControl()}
		<SearchSelect
			class="w-56 {nextBoot === 'menu' ? 'has-[input[aria-expanded=false]]:text-muted-foreground' : ''}"
			items={[{ value: 'menu', label: 'Boot menu' }, ...entries.map((e) => ({ value: e.id, label: e.name }))]}
			value={nextBoot}
			onpick={(id) => (nextBoot = id)}
			onclear={nextBoot !== 'menu' && (() => (nextBoot = 'menu'))}
			clearLabel="Take back the next boot"
			quiet={nextBoot === 'menu'}
			aria-label="Next boot"
		/>
	{/snippet}
	{#snippet timeoutControl()}
		<Field.Field class="w-28 gap-1">
			<Input id="t-timeout" bind:value={timeout} aria-invalid={!(Number(timeout) >= 0)} />
			{#if !(Number(timeout) >= 0)}<Field.Error class="text-xs">A number of seconds</Field.Error>{/if}
		</Field.Field>
	{/snippet}
	{#snippet switchControl()}<Switch id="t-auto" bind:checked={autoUpdate} />{/snippet}
	{#snippet toggleControl()}
		<ToggleGroup.Root type="single" variant="outline" size="sm" bind:value={() => toggle, (v) => v && (toggle = v)}>
			{#each ['Auto', 'DE', 'UK', 'US', 'ISO'] as r (r)}
				<ToggleGroup.Item value={r.toLowerCase()} class="px-3 text-xs">{r}</ToggleGroup.Item>
			{/each}
		</ToggleGroup.Root>
	{/snippet}
	{#snippet disabledControl()}<Input class="w-56" value="eth0 · 192.168.1.2" disabled />{/snippet}
	{#snippet uploadControl()}<Button variant="outline"><PlusIcon /> Add picture</Button>{/snippet}

	<!-- a card with a footer, like the server settings with Save -->
	<Card.Root>
		<Card.Header>
			<Card.Title>Server (form rows)</Card.Title>
			<Card.Description>Like the settings page. The border must still show on the muted footer.</Card.Description>
		</Card.Header>
		<Card.Content class="divide-y">
			{@render row('t-time', 'Update time', 'Every day, all images that are on.', timeControl)}
			{@render row('', 'Next boot', 'As in the table of the machines: plain text until something is set.', nextControl)}
			{@render row('t-timeout', 'Menu timeout', 'Seconds, 0 = wait forever.', timeoutControl)}
			{@render row('t-auto', 'Update automatically', 'A switch in a row.', switchControl)}
			{@render row('', 'Date & time', 'Toggle group.', toggleControl)}
			{@render row('', 'Interface', 'Disabled input.', disabledControl)}
			{@render row('', 'Splash pictures', 'One at random per boot.', uploadControl)}
		</Card.Content>
		<Card.Footer class="justify-end"><Button>Save</Button></Card.Footer>
	</Card.Root>

	{#snippet empty()}
		<Empty.Root class="border border-dashed">
			<Empty.Header>
				<Empty.Media variant="icon"><ListIcon /></Empty.Media>
				<Empty.Title>No images yet</Empty.Title>
				<Empty.Description>24 built-in images are ready to use: installers, rescue and security systems, tools. Pick one, PXEChamp keeps it up to date.</Empty.Description>
			</Empty.Header>
			<Empty.Content class="flex-row flex-wrap justify-center gap-2">
				<Button><PlusIcon /> Add image</Button>
			</Empty.Content>
		</Empty.Root>
	{/snippet}
	{@render section('Empty state', '', empty)}

	<ConfirmDialog bind:open={removing} title="Delete Debian Trixie?" onconfirm={() => {}}>
		Takes it out of the boot menu and deletes its files ({bytes(52 * MB)}).
	</ConfirmDialog>
	<AddImage {entries} bind:open={adding} onadd={(e) => Object.assign(e, { enabled: true, status: 'pending' })} />
{/if}
