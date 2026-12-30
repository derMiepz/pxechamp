<script>
	// Files dropped on the screen of a machine, or chosen (add), go to its Linux (dropfile.go), one after the other. It lies
	// over the screen, on: the machine takes files now
	import { toast } from 'svelte-sonner';
	import { bytes } from '#lib/format.js';
	import { forget, measure, speedText } from '#lib/speed.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Progress } from '#lib/components/ui/progress/index.js';
	import XIcon from '@lucide/svelte/icons/x';

	let { mac, on } = $props();
	let box = $state(null), over = $state(false), now = $state(null); // now: { name, percent }
	let queue = [], socket, stopped;

	const files = (ev) => on && ev.dataTransfer?.types.includes('Files');
	function drag(ev) {
		if (!files(ev)) return (over = false);
		ev.preventDefault(); // beside the screen, too: the browser would leave the page and open the file
		over = box.parentElement.contains(ev.target);
		ev.dataTransfer.dropEffect = over ? 'copy' : 'none';
	}
	function drop(ev) {
		if (!files(ev)) return;
		ev.preventDefault();
		over = false;
		if (!box.parentElement.contains(ev.target)) return;
		for (const i of ev.dataTransfer.items) {
			if (i.kind !== 'file') continue;
			const file = i.getAsFile();
			if (i.webkitGetAsEntry()?.isDirectory) toast.error(`${file?.name ?? 'This'} is a folder. Pack it into one file first.`);
			else if (file) queue.push(file);
		}
		if (!now) copyAll();
	}
	export function add(files) {
		queue.push(...files);
		if (!now) copyAll();
	}

	async function copyAll() {
		const paths = [];
		stopped = false;
		while (queue.length && !stopped) {
			const file = queue.shift();
			now = { name: file.name, percent: 0 };
			try {
				paths.push(await copy(file));
			} catch (e) {
				if (!stopped) toast.error(e.message, { duration: 10_000 });
			}
		}
		now = null;
		forget('drop');
		queue = [];
		if (!paths.length) return;
		const at = paths[0].lastIndexOf('/');
		const what = paths.length > 1 ? `${paths.length} files are` : `${paths[0].slice(at + 1)} is`;
		toast.success(`${what} in ${paths[0].slice(0, at) || '/'}`, { duration: 10_000 });
	}

	const PART = 1 << 15, AHEAD = 1 << 20; // bytes of a message, and on the way
	function copy(file) {
		return new Promise((resolve, reject) => {
			const s = new WebSocket(`${location.origin.replace('http', 'ws')}/api/clients/${mac}/file?${new URLSearchParams({ name: file.name, size: file.size })}`);
			const fail = (text) => (reject(new Error(text)), s.close());
			let sent = 0, done = 0, busy = false;
			async function send() {
				if (busy) return;
				busy = true;
				try {
					while (sent < file.size && sent - done < AHEAD && s.readyState === WebSocket.OPEN) {
						const part = await file.slice(sent, sent + PART).arrayBuffer();
						s.send(part);
						sent += part.byteLength;
					}
				} catch {
					fail(`${file.name} can't be read.`);
				}
				busy = false;
			}
			s.onmessage = (ev) => {
				const m = JSON.parse(ev.data);
				if (m.path) return resolve(m.path), s.close();
				if (m.free !== undefined) return fail(`${file.name} needs ${bytes(file.size)}, but the machine has only ${bytes(m.free)} free.`);
				if (m.error) return fail(`${file.name} was not copied: ${m.error}`);
				done = m.done;
				now.percent = (100 * done) / (file.size || 1);
				measure('drop', done, file.name);
				send();
			};
			s.onclose = () => fail(`${file.name} was not copied. Try again, or restart the machine.`);
			socket = s;
		});
	}
	function stop() {
		stopped = true;
		socket.close();
	}
	$effect(() => () => now && stop());
</script>

<svelte:window ondragenter={drag} ondragover={drag} ondragleave={(ev) => !ev.relatedTarget && (over = false)} ondrop={drop} />

<div bind:this={box} class="pointer-events-none absolute inset-0 grid place-items-center p-4">
	{#if over}
		<div class="absolute inset-0 rounded-md border-2 border-dashed border-white/70 bg-black/50"></div>
		<p class="bg-background text-foreground relative rounded-md border px-4 py-3 text-sm shadow-sm">Drop it to copy it to the machine</p>
	{:else if now}
		<div class="bg-background text-foreground pointer-events-auto grid w-full max-w-sm grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 self-end rounded-md border px-4 py-3 text-sm shadow-sm">
			<span class="flex min-w-0"><span class="truncate">{now.name}</span><span class="text-muted-foreground shrink-0 whitespace-pre tabular-nums">{speedText('drop')}</span></span>
			<Button variant="ghost" size="icon-sm" class="phone:size-11 row-span-2" aria-label="Stop copying" title="Stop copying" onclick={stop}><XIcon class="size-4" /></Button>
			<Progress value={now.percent} aria-label="Copying {now.name}" />
		</div>
	{/if}
</div>
