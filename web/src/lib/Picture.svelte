<script>
	// The picture of a graphical Linux (picture.go): the tiles that changed come in, mouse and keys go back.
	import { show as draw } from '#lib/tiles.js';

	// socket: the one that the tiles come from. problem: why there is no picture
	// shape: its width by its height, once there is one
	let { socket, problem, shape = $bindable(0) } = $props();
	let canvas = $state(), catcher = $state(), size = $state({ w: 0, h: 0 });

	// one after the other; it throws when a message is broken, then all of it has to come again
	let last = null, drawing = Promise.resolve();
	export function show(message) {
		const now = drawing.then(async () => {
			if (!canvas) return; // the screen shows text again
			const old = last;
			last = null;
			last = await draw(canvas, old, message);
			if (size.w !== last.w || size.h !== last.h) (size = { w: last.w, h: last.h }), (shape = last.w / last.h);
		});
		drawing = now.catch(() => {});
		return now;
	}

	// what the line does not take yet waits here, of the moves only the last
	let events = [], timer;
	function send(...more) {
		for (const e of more) {
			if (e.t === 'p' && events.at(-1)?.t === 'p') events.pop();
			events.push(e);
		}
		flush();
	}
	function flush() {
		clearTimeout(timer);
		if (socket?.readyState !== WebSocket.OPEN) return (events = []);
		if (socket.bufferedAmount) return (timer = setTimeout(flush, 10));
		socket.send(Uint8Array.from(events.splice(0).flatMap((e) => [e.t.charCodeAt(0), e.a, e.a >> 8, e.b, e.b >> 8])));
	}
	function at(ev) {
		const r = canvas.getBoundingClientRect();
		const part = (v) => Math.round(Math.min(1, Math.max(0, v)) * 65535);
		return { t: 'p', a: part((ev.clientX - r.left) / r.width), b: part((ev.clientY - r.top) / r.height) };
	}
	const button = (ev) => [0, 2, 1][ev.button] ?? 0;

	// the key codes of Linux, by the place of the key
	const codes = { Escape: 1, Minus: 12, Equal: 13, Backspace: 14, Tab: 15, BracketLeft: 26, BracketRight: 27, Enter: 28, ControlLeft: 29, Semicolon: 39, Quote: 40, Backquote: 41,
		ShiftLeft: 42, Backslash: 43, Comma: 51, Period: 52, Slash: 53, ShiftRight: 54, NumpadMultiply: 55, AltLeft: 56, Space: 57, CapsLock: 58, F11: 87, F12: 88, IntlBackslash: 86,
		NumpadEnter: 96, ControlRight: 97, NumpadDivide: 98, AltRight: 100, Home: 102, ArrowUp: 103, PageUp: 104, ArrowLeft: 105, ArrowRight: 106, End: 107, ArrowDown: 108, PageDown: 109,
		Insert: 110, Delete: 111, MetaLeft: 125, MetaRight: 126 };
	[...'QWERTYUIOP'].forEach((k, i) => (codes['Key' + k] = 16 + i));
	[...'ASDFGHJKL'].forEach((k, i) => (codes['Key' + k] = 30 + i));
	[...'ZXCVBNM'].forEach((k, i) => (codes['Key' + k] = 44 + i));
	[...'1234567890'].forEach((k, i) => (codes['Digit' + k] = 2 + i));
	for (let i = 1; i <= 10; i++) codes['F' + i] = 58 + i;
	const down = new Set(); // the machine repeats them by itself
	function key(ev) {
		const a = codes[ev.code], b = ev.type === 'keydown' ? 1 : 0;
		if (!a || ev.metaKey || (a === 15 && ev.shiftKey)) return; // Shift+Tab leaves it
		if (a === 47 && ev.ctrlKey && ev.shiftKey) return catcher.focus(); // Ctrl+Shift+V: the browser pastes, see Screen.svelte
		ev.preventDefault();
		if (ev.repeat || (!b && !down.delete(a))) return;
		if (b) down.add(a);
		send({ t: 'k', a, b });
	}
	function release() {
		send(...[...down].map((a) => ({ t: 'k', a, b: 0 })));
		down.clear();
	}
	// for Paste.svelte: done when the line has taken all
	export async function type(events_) {
		release();
		if (socket?.readyState !== WebSocket.OPEN) throw new Error('no connection');
		send(...events_);
		while (events.length) await new Promise((next) => setTimeout(next, 10));
	}
	export const tap = (...keys) => send(...keys.map((a) => ({ t: 'k', a, b: 1 })), ...keys.toReversed().map((a) => ({ t: 'k', a, b: 0 })));
</script>

{#if problem}
	<p class="text-muted-foreground py-8 text-center text-sm">This graphical screen can't be shown ({problem}).</p>
{/if}
<!-- Firefox pastes only into a field -->
<input bind:this={catcher} tabindex="-1" aria-hidden="true" class="pointer-events-none absolute size-px opacity-0" onkeyup={() => canvas.focus()} />
<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<canvas
	bind:this={canvas}
	role="application"
	aria-label="Picture of the machine, {size.w} x {size.h}"
	tabindex="0"
	hidden={!!problem || !size.w}
	style:--shape={size.w / size.h}
	class="focus-visible:ring-ring h-auto w-full rounded-md outline-none focus-visible:ring-2"
	onkeydown={key}
	onkeyup={key}
	onblur={release}
	onpointermove={(ev) => ev.pointerType === 'mouse' && send(at(ev))}
	onpointerdown={(ev) => {
		canvas.focus();
		if (ev.pointerType === 'mouse') canvas.setPointerCapture(ev.pointerId), send(at(ev), { t: 'b', a: button(ev), b: 1 });
	}}
	onpointercancel={(ev) => ev.pointerType === 'mouse' && send({ t: 'b', a: button(ev), b: 0 })}
	onpointerup={(ev) => ev.pointerType === 'mouse' && send(at(ev), { t: 'b', a: button(ev), b: 0 })}
	onclick={(ev) => ev.pointerType !== 'mouse' && send(at(ev), { t: 'b', a: 0, b: 1 }, { t: 'b', a: 0, b: 0 })}
	oncontextmenu={(ev) => ev.preventDefault()}
	onwheel={(ev) => !ev.ctrlKey && (ev.preventDefault(), send({ t: 'w', a: ev.deltaY > 0 ? 65535 : 1, b: 0 }))}
></canvas>
