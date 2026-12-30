// the keyboard layouts that the small Linux of Quick install has (installer/pack)
const names = {
	us: 'English (US)', gb: 'English (UK)', de: 'German', ch: 'Swiss', fr: 'French', be: 'Belgian', es: 'Spanish', latam: 'Spanish (Latin America)',
	it: 'Italian', pt: 'Portuguese', br: 'Portuguese (Brazil)', nl: 'Dutch', dk: 'Danish', no: 'Norwegian', se: 'Swedish', fi: 'Finnish', pl: 'Polish',
	cz: 'Czech', sk: 'Slovak', hu: 'Hungarian', si: 'Slovenian', hr: 'Croatian', ro: 'Romanian', tr: 'Turkish'
};

// those that only Windows has (winKeyboards in wininstall.go)
const windows = {
	ee: 'Estonian', lt: 'Lithuanian', lv: 'Latvian', rs: 'Serbian (Latin)', ca: 'French (Canada)', bg: 'Bulgarian', gr: 'Greek', ru: 'Russian',
	ua: 'Ukrainian', il: 'Hebrew', sa: 'Arabic', th: 'Thai', jp: 'Japanese', kr: 'Korean', cn: 'Chinese (Simplified)', tw: 'Chinese (Traditional)'
};
export const windowsKeymaps = [...Object.keys(names), ...Object.keys(windows)];

// that of the language of the browser
export const guessKeymap = (list = Object.keys(names)) => list.find((k) => k === navigator.language.slice(0, 2)) ?? 'us';

// items for a SearchSelect; without a list all of them
export const keymapItems = (list = Object.keys(names)) => list.map((k) => ({ value: k, label: names[k] ?? windows[k] ?? k }));
