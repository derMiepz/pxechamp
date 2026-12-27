<script>
	// A console of one's own in the Linux that a client booted (shell.go). It goes on behind the other tabs of its box and
	// ends with the page.
	import { tick } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { copy } from '#lib/copy.js';
	import { freeSpace } from '#lib/freespace.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import ArrowDownIcon from '@lucide/svelte/icons/arrow-down';
	import ArrowLeftIcon from '@lucide/svelte/icons/arrow-left';
	import ArrowRightIcon from '@lucide/svelte/icons/arrow-right';
	import ArrowUpIcon from '@lucide/svelte/icons/arrow-up';
	import CheckIcon from '@lucide/svelte/icons/check';
	import CopyIcon from '@lucide/svelte/icons/copy';

	// linux: the one that is connected, null = none. shown: its tab is in front. large: the box is
	let { mac, linux, shown, large } = $props();
	let box = $state(null), again = $state(null), ended = $state(''), ctrl = $state(false);
	let terminal, socket;
	const free = freeSpace(() => shown && !large);
	let login = $state(null); // stays when the machine is gone
	$effect(() => {
		if (linux) login = linux.login;
	});
	export const holds = () => !ended && !!box?.contains(document.activeElement);
	export const focus = () => (ended ? again : terminal?.term)?.focus();

	let done = $state(false);
	function copied(ok) {
		if (!ok) return toast.error('Could not copy. Select the line and copy it yourself.');
		done = true;
		setTimeout(() => (done = false), 2000);
	}

	const problem = 'The console could not be opened.';
	$effect(() => {
		if (!box) return;
		let gone = false;
		import('#lib/terminal.js').then(({ createConsole }) => {
			if (gone) return;
			terminal = createConsole(box, { onkeys: type, onsize: (cols, rows) => send(`${cols} ${rows}`) });
			connect();
		}, () => (ended = problem));
		return () => {
			gone = true;
			socket?.close();
			terminal?.destroy();
			terminal = socket = null;
			ended = '';
		};
	});

	function connect() {
		const { term } = terminal;
		const s = new WebSocket(`${location.origin.replace('http', 'ws')}/api/clients/${mac}/shell?size=${term.cols}+${term.rows}`);
		s.binaryType = 'arraybuffer';
		let opened = false;
		s.onopen = () => (opened = true);
		s.onmessage = (ev) => term.write(new Uint8Array(ev.data), () => send('')); // "" = shown, send more
		s.onclose = () => {
			if (socket !== s) return;
			const here = holds();
			ended = opened ? 'The console has ended.' : problem;
			if (here) tick().then(() => again?.focus()); // Enter opens a new one
		};
		socket = s;
		ended = '';
		term.reset();
		term.write('\x18'); // ends a sequence that the last one left open
		term.focus();
	}
	const send = (message) => socket?.readyState === WebSocket.OPEN && socket.send(message);

	function type(bytes) {
		if (ctrl && bytes.length === 1) bytes[0] &= 0x1f;
		ctrl = false;
		for (let i = 0; i < bytes.length; i += 30_000) send(bytes.slice(i, i + 30_000));
	}
	const press = (text) => terminal?.term.input(text);
	const arrow = (letter) => press(terminal?.arrow(letter));
</script>

<svelte:window onpagehide={() => socket?.close()} />

{#snippet key(label, onclick, Icon = null, pressed)}
	<!-- it takes no focus: the keyboard of the phone would go -->
	<Button variant={pressed ? 'default' : 'outline'} class="h-11 touch-manipulation px-0" aria-label={label} aria-pressed={pressed} onpointerdown={(ev) => ev.preventDefault()} onmousedown={(ev) => ev.preventDefault()} {onclick}>
		{#if Icon}<Icon class="size-5" />{:else}{label}{/if}
	</Button>
{/snippet}

<div class={['flex flex-col gap-3', large ? 'phone:gap-2 h-full' : 'h-[min(34rem,calc(var(--free,100dvh)-9rem))] side:min-h-80 min-h-64']} style={free.style}>
	<div class="focus-within:ring-ring min-h-0 flex-1 rounded-md border p-2 focus-within:ring-2">
		<div bind:this={box} class="h-full overflow-hidden font-mono"></div>
	</div>
	{#if ended}
		<div role="status" class="flex flex-wrap items-center justify-between gap-2">
			{ended}
			{#if terminal}<Button bind:ref={again} class="phone:h-11" disabled={!linux} onclick={connect}>Open again</Button>{/if}
		</div>
	{:else}
		<div class="phone:grid hidden grid-cols-7 gap-1">
			{@render key('Esc', () => press('\x1b'))}
			{@render key('Tab', () => press('\t'))}
			{@render key('Ctrl', () => (ctrl = !ctrl), null, ctrl)}
			{@render key('Left', () => arrow('D'), ArrowLeftIcon)}
			{@render key('Up', () => arrow('A'), ArrowUpIcon)}
			{@render key('Down', () => arrow('B'), ArrowDownIcon)}
			{@render key('Right', () => arrow('C'), ArrowRightIcon)}
		</div>
	{/if}
	{#if login}
		{@const line = `ssh -p ${login.port} ${login.user}:${login.password}@${login.host}`}
		<div class={['text-sm', large && 'side:hidden']}>
			<div class="flex items-center gap-2">
				<!-- one click marks all of it -->
				<code class="font-mono break-all select-all">{line}</code>
				<Button variant="outline" size="icon-sm" class="phone:size-11 shrink-0 touch-manipulation" aria-label="Copy the SSH command" onclick={() => copied(copy(line))}>
					{#if done}<CheckIcon class="phone:size-5 size-3.5" />{:else}<CopyIcon class="phone:size-5 size-3.5" />{/if}
				</Button>
			</div>
			<p class="text-muted-foreground text-xs">Host key: <span class="break-all">{login.fingerprint}</span></p>
		</div>
	{/if}
</div>
