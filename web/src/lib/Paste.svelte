<script>
	// Types a text on the machine, which has no clipboard that a browser could reach. ask() opens it; a short line for a
	// screen that takes characters goes there at once. A desktop gets keys, so somebody has to say its layout.
	import { keymapItems } from '#lib/keymaps.js';
	import { plain } from '#lib/form.js';
	import { characters, clean, typist } from '#lib/typing.js';
	import SearchSelect from '#lib/SearchSelect.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Progress } from '#lib/components/ui/progress/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { toast } from 'svelte-sonner';

	// linux: the screen as it is now, null = none. boot: another one, and the layout is asked for again
	// keys(text): types characters. input(events): sends keys, see Picture.svelte. onclose: the dialog has closed
	let { linux, boot, keys, input, onclose, busy = $bindable(false) } = $props();
	let open = $state(false), text = $state(''), done = $state(0), stopped = false;
	let picked = $state({}); // { layout, boot }

	const way = $derived(!linux || (linux.problem && !linux.chars) ? '' : linux.windows ? 'windows' : linux.graphics && !linux.chars ? 'keys' : 'text');
	const layout = $derived(picked.boot === boot ? picked.layout : '');
	const chars = $derived([...text]);
	const strokes = $derived(way === 'windows' ? characters : way === 'keys' && layout ? typist(layout) : null); // events for a character
	const missing = $derived(strokes ? [...new Set(chars.filter((c) => !strokes(c)))] : []);
	const ready = $derived(!!way && !!text && !missing.length && (way === 'text' || !!strokes));
	export const can = () => !!way;

	export function ask(pasted = '') {
		if (busy || !way) return;
		text = clean(pasted);
		if (text && way !== 'keys' && text.length <= 500 && !/[\n\t]/.test(text)) type();
		else open = true;
	}

	async function type() {
		const where = () => way + linux?.tty, start = where(), all = chars;
		busy = true;
		stopped = false;
		done = 0;
		try {
			while (done < all.length && !stopped) {
				if (where() !== start) throw new Error('the screen has changed');
				if (way === 'text') {
					await keys(all.slice(done, done + 8).join('').replaceAll('\n', '\r')); // 32 bytes at once
					done = Math.min(done + 8, all.length);
				} else {
					await input(strokes(all[done]));
					done++;
					await new Promise((next) => setTimeout(next, 30)); // a desktop loses keys that come faster
				}
			}
		} catch (e) {
			if (e.status !== 401) toast.error(`Only ${done} of ${all.length} characters were typed: ${e.message}`, { duration: 10_000 });
		}
		busy = open = false;
		text = '';
	}
	$effect(() => () => (stopped = true));
</script>

<Dialog.Root bind:open={() => open, (v) => ((open = v), v || (busy ? (stopped = true) : (text = '')))}>
	<Dialog.Content class="sm:max-w-lg" onCloseAutoFocus={(ev) => (ev.preventDefault(), onclose())}>
		<form class="grid min-w-0 gap-4" onsubmit={(ev) => (ev.preventDefault(), ready && !busy && type())}>
			<Dialog.Header><Dialog.Title>Paste</Dialog.Title></Dialog.Header>
			<Field.Field data-invalid={!!missing.length}>
				<Textarea bind:value={() => text, (v) => (text = clean(v))} aria-label="Text" readonly={busy} aria-invalid={!!missing.length} class="max-h-48 min-h-24 font-mono break-all" {...plain} />
				{#if missing.length}<Field.Error>Not on this keyboard: {missing.slice(0, 10).join(' ')}</Field.Error>{/if}
				{#if text.includes('\n')}<Field.Description>Each new line presses Enter.</Field.Description>{/if}
			</Field.Field>
			{#if way === 'keys'}
				<Field.Field>
					<Field.Label for="paste-layout">Keyboard layout of the machine</Field.Label>
					<SearchSelect id="paste-layout" class="phone:h-11" items={keymapItems()} value={layout} onpick={(v) => (picked = { layout: v, boot })} placeholder="Pick the one that is set there" disabled={busy} />
				</Field.Field>
			{/if}
			{#if busy}<Progress value={(100 * done) / chars.length} aria-label="Typing" />{/if}
			<Dialog.Footer>
				<Button variant="outline" class="phone:h-11" onclick={() => (busy ? (stopped = true) : (open = false))}>{busy ? 'Stop' : 'Cancel'}</Button>
				<Button type="submit" class="phone:h-11" disabled={!ready || busy}>Type it</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
