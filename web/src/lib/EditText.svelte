<script module>
	const drafts = $state({}); // what is being typed, by id: it outlives the login card and another page in between
</script>

<script>
	// A text that is edited where it stands: a click on it opens a field over it, of the same size.
	// One line: Enter and leaving the field save. long: a row of a list, with Save and Cancel below it, or Ctrl+Enter. Ctrl+S saves both.
	import { flushSync } from 'svelte';
	import { cn } from '#lib/utils.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import PencilIcon from '@lucide/svelte/icons/pencil';

	// empty: shown when there is no text. save(text) throws when it fails
	let { id, label, value, empty, max, long = false, save, class: className } = $props();
	const uid = $props.id();
	const editing = $derived(id in drafts);
	const changed = $derived(editing && drafts[id].trim() !== value);
	let field = $state(null), button = $state(null);
	let busy = $state(false), asking = $state(false), error = $state('');

	// at once, within the click: else a phone shows no keyboard
	function open() {
		drafts[id] = value;
		flushSync();
		field.focus();
		field.setSelectionRange(value.length, value.length);
	}
	function close(focus = true) {
		error = '';
		delete drafts[id];
		flushSync();
		if (focus) button?.focus();
	}
	async function done(focus) {
		if (busy || !editing) return;
		if (!changed) return close(focus);
		busy = true;
		error = '';
		try {
			await save(drafts[id].trim());
			close(focus);
		} catch (e) {
			error = e.message;
		} finally {
			busy = false;
		}
	}
	function onkeydown(ev) {
		if (ev.isComposing || busy) return;
		// later: the same key would close the question
		if (ev.key === 'Escape') long && changed ? setTimeout(() => (asking = true)) : close();
		else if ((ev.key === 'Enter' && !long) || (['Enter', 's'].includes(ev.key) && (ev.ctrlKey || ev.metaKey))) {
			ev.preventDefault();
			done();
		}
	}
	// the window that loses the focus is not left
	const onblur = () => !long && document.hasFocus() && done(false);
	const oninput = () => !long && (drafts[id] = drafts[id].replace(/\s*\n\s*/g, ' ')); // pasted

	// the field and the text below it break their lines at the same places. An iPhone zooms into a field with smaller letters
	const same = $derived(['min-h-0 rounded-lg border py-1 pl-2 text-left whitespace-pre-wrap wrap-anywhere', long ? 'pr-2 phone:py-0.5' : 'pr-8 phone:py-2.5', className, long && editing && 'phone:text-base phone:leading-5']);
</script>

<svelte:window onbeforeunload={(ev) => long && changed && ev.preventDefault()} />

<ConfirmDialog bind:open={asking} title="Discard your changes?" confirm="Discard" keep="Keep editing" onconfirm={() => close(false)} onCloseAutoFocus={(ev) => (ev.preventDefault(), (field ?? button)?.focus())} />

<!-- the text starts where that of the card does -->
<div class={['-ml-2.25 grid min-w-0', long && '-my-1.25 phone:-my-0.75']}>
	{#if editing}
		<!-- not seen: it gives the field the size of its text, also of an empty last line -->
		<div aria-hidden="true" class={cn('invisible col-start-1 row-start-1', same)}>{drafts[id] || empty}&#8203;</div>
		<Textarea
			bind:ref={field}
			bind:value={drafts[id]}
			{onkeydown}
			{onblur}
			{oninput}
			class={cn('col-start-1 row-start-1 field-sizing-fixed h-full resize-none overflow-hidden', same)}
			rows={1}
			maxlength={max}
			readonly={busy}
			placeholder={empty}
			aria-label={label}
			aria-invalid={!!error}
			aria-describedby={error ? `${uid}-error` : undefined}
			enterkeyhint={long ? undefined : 'done'}
			autocomplete="off"
		/>
	{:else}
		<Button bind:ref={button} variant="ghost" onclick={open} aria-label="Edit {label.toLowerCase()}: {value || empty}" title="Edit" class={cn('relative col-start-1 row-start-1 block h-auto w-fit max-w-full shrink select-text', same, 'border-transparent', long && 'phone:after:absolute phone:after:inset-x-0 phone:after:-inset-y-2.5', long && !value && 'text-muted-foreground')}>{value || empty}{#if !long}<PencilIcon class="text-muted-foreground phone:top-4.25 absolute top-2.75 right-2.5 size-3.5 opacity-0 group-hover/button:opacity-100 group-focus-visible/button:opacity-100 [@media(hover:none)]:opacity-100" />{/if}</Button>
	{/if}
</div>
{#if editing && long}
	<div class="mt-3.25 flex gap-2">
		<Button size="sm" class="phone:h-11 phone:px-4" loading={busy} onclick={() => done()}>Save</Button>
		<Button size="sm" variant="outline" class="phone:h-11 phone:px-4" disabled={busy} onclick={() => close()}>Cancel</Button>
	</div>
{/if}
{#if error}<p id="{uid}-error" role="alert" class="text-destructive mt-1 text-sm font-normal wrap-anywhere">{error}</p>{/if}
