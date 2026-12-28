package server

import (
	"os/exec"
	"testing"
)

// TestPaste: with each keyboard layout there are keys for all characters of ASCII and for the letters of its own, and they
// type that character: the levels of the layout say so again. What one can not type is left out.
func TestPaste(t *testing.T) {
	out, err := exec.Command("node", "--input-type=module", "-e", `
		import { characters, clean, typist } from './web/src/lib/typing.js';
		import { keyboards, keys } from './web/src/lib/keyboards.js';
		const accents = new Map([[0x302, '^'], [0x300, String.fromCharCode(96)], [0x303, '~']]); // a dead key and the space bar
		const typed = (rows, events) => { // what the machine makes of the keys
			let text = '', dead = '', shift = 0, altgr = 0;
			for (const { t, a, b } of events) {
				if (t !== 'k') throw new Error('no key');
				if (a === 42) shift = b;
				else if (a === 100) altgr = 2 * b;
				else if (b) {
					const c = a === 57 ? ' ' : a === 28 ? '\n' : a === 15 ? '\t' : [...rows[shift + altgr]][keys.indexOf(a)];
					if (/\p{M}/u.test(c)) dead = c;
					else text += dead ? (c === ' ' ? accents.get(dead.charCodeAt(0)) : (c + dead).normalize('NFC')) : c, dead = '';
				}
			}
			if (shift || altgr || dead) throw new Error('a key stays down');
			return text;
		};
		const own = { de: 'öÄß€é', fr: 'éèçàùÊ', es: 'ñÑ¿á', se: 'åÄö', pl: 'ąŁż', cz: 'řžŮ', tr: 'ğİı', pt: 'ãçÕ' };
		const ascii = '\n\t' + Array.from({ length: 95 }, (_, i) => String.fromCharCode(32 + i)).join('');
		for (const [name, rows] of Object.entries(keyboards)) {
			const type = typist(name);
			for (const c of ascii + (own[name] ?? '')) {
				const events = type(c);
				if (!events) console.log(name, 'has no key for', c);
				else if (typed(rows, events) !== c) console.log(name, 'types', typed(rows, events), 'for', c);
			}
		}
		if (typist('us')('日')) console.log('us types 日');
		const text = clean('a\r\nb\rc\x1b\x07\td\x7f');
		if (text !== 'a\nb\nc\td') console.log('clean:', JSON.stringify(text));
		if (characters('😀').map((e) => e.a).join() !== '55357,55357,56832,56832') console.log('characters:', characters('😀'));
	`).CombinedOutput()
	if err != nil || len(out) > 0 {
		t.Errorf("%v\n%s", err, out)
	}
}
