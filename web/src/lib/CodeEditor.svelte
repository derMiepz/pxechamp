<script module>
	let loaded; // editor.js
	// a page that has an editor in a dialog calls it early: then the dialog opens with the colors
	export const loadEditor = () => import('#lib/editor.js').then((m) => (loaded = m));
</script>

<script>
	// A Textarea with colors and line numbers. Until the editor is loaded it looks empty. When that fails or takes long, it is a plain one.
	import { flushSync, onMount } from 'svelte';
	import { cn } from '#lib/utils.js';
	import { plain } from '#lib/form.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';

	// language: shell, yaml, xml or plain. broken: { line, reason } where the YAML can not be read, else null
	let { value = $bindable(''), broken = $bindable(null), language, placeholder = '', oninput, class: className, ...rest } = $props();

	let box = $state(null);
	let textarea = $state(null);
	let editor = $state.raw(null);
	let isPlain = $state(false);
	onMount(() => {
		let gone = false;
		const long = setTimeout(() => (isPlain = true), 3000);
		function show({ createEditor }) {
			if (gone) return;
			const focused = document.activeElement === textarea;
			const selection = { anchor: textarea.selectionStart, head: textarea.selectionEnd };
			editor = createEditor(box, {
				text: value,
				onchange: (text) => {
					if (text === value) return;
					value = text;
					oninput?.();
				},
				onbroken: (found) => (broken = found)
			});
			if (!focused) return;
			flushSync(); // hidden until now, that takes no focus
			editor.view.dispatch({ selection });
			editor.view.focus();
		}
		if (loaded) show(loaded);
		else loadEditor().then(show, () => (isPlain = true));
		return () => {
			gone = true;
			clearTimeout(long);
			editor?.destroy();
		};
	});
	$effect(() => {
		const attributes = Object.fromEntries(Object.entries(rest).map(([k, v]) => [k, String(v)]));
		editor?.update(value, language, placeholder, attributes);
	});
</script>

{#if !editor}
	<Textarea
		bind:ref={textarea}
		bind:value
		{oninput}
		{placeholder}
		class={cn('field-sizing-fixed resize-none font-mono', className, !isPlain && 'text-transparent placeholder:text-transparent')}
		{...rest}
		{...plain}
	/>
{/if}
<!-- the look of Textarea. One line height for both font sizes: CodeMirror does not notice when it changes -->
<div
	bind:this={box}
	class={cn(
		'border-input dark:bg-input/30 text-foreground focus-within:border-ring focus-within:ring-ring/50 has-[[aria-invalid=true]]:border-destructive has-[[aria-invalid=true]]:ring-destructive/20 dark:has-[[aria-invalid=true]]:border-destructive/50 dark:has-[[aria-invalid=true]]:ring-destructive/40 overflow-hidden rounded-lg border bg-transparent font-mono text-base leading-6 transition-colors [contain:size] focus-within:ring-3 has-[[aria-invalid=true]]:ring-3 md:text-sm',
		className,
		!editor && 'hidden'
	)}
></div>
