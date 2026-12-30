// CodeMirror with what the post-install scripts and the answer files need. Large, so only CodeEditor.svelte loads it, when it shows.
import { Compartment, EditorState, StateEffect, StateField } from '@codemirror/state';
import { Decoration, EditorView, keymap, lineNumbers, placeholder } from '@codemirror/view';
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
import { HighlightStyle, StreamLanguage, syntaxHighlighting } from '@codemirror/language';
import { shell } from '@codemirror/legacy-modes/mode/shell';
import { xml } from '@codemirror/legacy-modes/mode/xml';
import { yaml } from '@codemirror/legacy-modes/mode/yaml';
import { tags as t } from '@lezer/highlight';
import { YAML11_SCHEMA, load } from 'js-yaml';

const languages = { shell: StreamLanguage.define(shell), yaml: StreamLanguage.define(yaml), xml: StreamLanguage.define(xml), plain: [] };

// the colors are in layout.css
const colors = HighlightStyle.define([
	{ tag: [t.comment, t.meta], color: 'var(--code-comment)' },
	{ tag: [t.string, t.special(t.string), t.quote], color: 'var(--code-string)' },
	{ tag: t.keyword, color: 'var(--code-keyword)' },
	{ tag: [t.atom, t.standard(t.variableName), t.tagName], color: 'var(--code-name)' },
	{ tag: [t.number, t.attributeName, t.variableName, t.definition(t.variableName)], color: 'var(--code-value)' }
]);

const theme = EditorView.theme({
	'&': { height: '100%' },
	'&.cm-focused': { outline: 'none' },
	'.cm-scroller': { fontFamily: 'inherit', lineHeight: 'inherit' },
	'.cm-content': { padding: '0.5rem 0', caretColor: 'var(--foreground)' },
	'.cm-line': { padding: '0 0.625rem 0 0.5rem' },
	'.cm-gutters': { backgroundColor: 'transparent', color: 'var(--muted-foreground)', border: 'none' },
	'.cm-lineNumbers .cm-gutterElement': { minWidth: '2rem', padding: '0 0.25rem 0 0.5rem' },
	'.cm-placeholder': { color: 'var(--muted-foreground)' },
	'.cm-broken': {
		backgroundColor: 'color-mix(in oklab, var(--warning) 10%, transparent)',
		boxShadow: 'inset 2px 0 var(--warning)'
	}
});

// the line where the YAML breaks, 0 = none
const setBroken = StateEffect.define();
const broken = StateField.define({
	create: () => Decoration.none,
	update(marks, tr) {
		marks = marks.map(tr.changes);
		for (const e of tr.effects)
			if (e.is(setBroken))
				marks = e.value ? Decoration.set(Decoration.line({ class: 'cm-broken' }).range(tr.state.doc.line(e.value).from)) : Decoration.none;
		return marks;
	},
	provide: (field) => EditorView.decorations.from(field)
});

function check(text) {
	try {
		load(text, { schema: YAML11_SCHEMA }); // as cloud-init reads it, with !!binary
	} catch (e) {
		if (e.mark) return { line: e.mark.line + 1, reason: e.reason };
	}
	return null;
}

// onchange gets the text, onbroken { line, reason } or null
export function createEditor(parent, { text, onchange, onbroken }) {
	const options = new Compartment();
	let language, timer;
	function checkSoon() {
		clearTimeout(timer);
		timer = setTimeout(() => {
			const found = language === 'yaml' ? check(view.state.doc.toString()) : null;
			if (found) found.line = Math.min(found.line, view.state.doc.lines);
			view.dispatch({ effects: setBroken.of(found?.line ?? 0) });
			onbroken(found);
		}, 500);
	}
	const view = new EditorView({
		parent,
		state: EditorState.create({
			doc: text,
			extensions: [
				options.of([]),
				broken,
				lineNumbers(),
				history(),
				EditorView.lineWrapping,
				syntaxHighlighting(colors),
				theme,
				// Tab indents, Esc then Tab leaves (CodeMirror does that): so Esc is not for the dialog around it
				keymap.of([...defaultKeymap, ...historyKeymap, indentWithTab]),
				EditorView.domEventHandlers({ keydown: (e) => void (e.key === 'Escape' && e.stopPropagation()) }),
				EditorView.updateListener.of((u) => {
					if (!u.docChanged) return;
					onchange(u.state.doc.toString());
					checkSoon();
				})
			]
		})
	});
	// the keyboard of a phone came up: the line one is on stays in sight
	const showCursor = () =>
		requestAnimationFrame(() => view.hasFocus && view.dispatch({ effects: EditorView.scrollIntoView(view.state.selection.main) }));
	window.visualViewport?.addEventListener('resize', showCursor);

	return {
		view,
		update(text, lang, hint, attributes) {
			const changes = text === view.state.doc.toString() ? undefined : { from: 0, to: view.state.doc.length, insert: text };
			view.dispatch({
				changes,
				effects: options.reconfigure([languages[lang], placeholder(hint), EditorView.contentAttributes.of(attributes)])
			});
			if (lang !== language) checkSoon();
			language = lang;
		},
		destroy() {
			clearTimeout(timer);
			window.visualViewport?.removeEventListener('resize', showCursor);
			view.destroy();
		}
	};
}
