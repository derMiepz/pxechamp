// Vite plugin: a page of ../guide becomes { title, html } when the web UI is built. Only our own
// files, so the HTML is safe to show.
import { Marked } from 'marked';

// as GitHub makes them; TestGuideLinks (help_test.go) knows the same rule
const slug = (text) => text.toLowerCase().replace(/[^\p{L}\p{N} _-]/gu, '').replaceAll(' ', '-');
// network.md#ports is /docs/network#ports, README.md the start page
const link = (href) => href.replace(/^([a-z-]+)\.md/, '/docs/$1').replace(/^README\.md/, '/docs');

// for the search (Commands.svelte): ?headings gives only the headings of a page, its title first
let headings = [];
const marked = new Marked({
	walkTokens: (t) => t.type === 'link' && (t.href = link(t.href)),
	renderer: {
		heading({ tokens, text, depth }) {
			headings.push({ id: slug(text), text: this.parser.parseInline(tokens, this.parser.textRenderer) });
			return `<h${depth} id="${slug(text)}">${this.parser.parseInline(tokens)}</h${depth}>\n`;
		}
	}
});
// a wide table scrolls in its own box
const scroll = (html) => html.replaceAll('<table>', '<div><table>').replaceAll('</table>', '</table></div>');

export const guide = {
	name: 'guide',
	enforce: 'pre',
	transform(md, id) {
		const only = id.endsWith('.md?headings');
		if (!only && !id.endsWith('.md')) return;
		headings = [];
		const page = { title: md.match(/^# (.+)/)[1], html: scroll(marked.parse(md)) };
		return { code: `export default ${JSON.stringify(only ? headings : page)}`, map: null, moduleType: 'js' };
	}
};
