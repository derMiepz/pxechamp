// How the text for Paste gets to the machine (Paste.svelte). A text console and Windows Setup take characters; a desktop
// only knows keys, so there the layout that is set on it counts.
import { keyboards, keys } from './keyboards.js';

const SHIFT = 42, ALTGR = 100, ENTER = 28, TAB = 15, SPACE = 57;
const accents = { '^': '\u{302}', '`': '\u{300}', '~': '\u{303}' }; // what a dead key and the space bar type

// clean leaves only what one can type, with \n for a new line.
export const clean = (text) => text.replace(/\r\n?/g, '\n').replace(/[\0-\x08\x0b-\x1f\x7f-\x9f]/g, '');

const key = (a, b) => ({ t: 'k', a, b });
const press = (...codes) => [...codes.map((a) => key(a, 1)), ...codes.toReversed().map((a) => key(a, 0))]; // together

// characters gives the events that type a character in Windows Setup.
export const characters = (c) => (c === '\n' ? press(ENTER) : c === '\t' ? press(TAB)
	: c.split('').flatMap((u) => [1, 0].map((b) => ({ t: 'u', a: u.charCodeAt(0), b }))));

// typist gives a function for a layout: the events that type a character, null: that has no key for it.
export function typist(layout) {
	const at = new Map([['\n', [ENTER]], ['\t', [TAB]], [' ', [SPACE]]]);
	keyboards[layout].forEach((row, level) =>
		[...row].forEach((c, i) => at.has(c) || at.set(c, [...(level & 1 ? [SHIFT] : []), ...(level & 2 ? [ALTGR] : []), keys[i]])));
	return (c) => {
		if (at.has(c)) return press(...at.get(c));
		const [base, accent, more] = accents[c] ? [' ', accents[c]] : c.normalize('NFD');
		return accent && !more && at.has(base) && at.has(accent) ? [accent, base].flatMap((k) => press(...at.get(k))) : null;
	};
}
