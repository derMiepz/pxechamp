// Display preferences of this browser, kept in localStorage (light/dark and the color theme
// are mode-watcher's own: setMode, setTheme; the themes' colors are in themes.css).
// region decides how dates and times look and the first day of the week:
//   auto: the browser's language/region | de: 15.11.2026, 14:30, Monday
//   uk: 15/11/2026, 14:30, Monday | us: 11/15/2026, 2:30 PM, Sunday | iso: 2026-11-15, 14:30, Monday

import { theme } from 'mode-watcher';

const KEY = 'pxechamp-prefs';
const defaults = { region: 'auto', sort: '-boot' }; // sort: of the machines (sortClients in format.js), with a minus from the end

// the color themes (mode-watcher sets the value as data-theme on <html>; default = '' there,
// the colors in layout.css); light/dark = [background, primary], the swatch in the settings
export const themes = [
	{ value: 'default', label: 'Default', light: ['#ffffff', '#171717'], dark: ['#0a0a0a', '#e5e5e5'] },
	{ value: 'champ', label: 'Champ', light: ['#f3eee3', '#e8b020'], dark: ['#15120e', '#e8b020'] },
	{ value: 'jetbrains', label: 'JetBrains', light: ['#e9eaee', '#3871e1'], dark: ['#26282c', '#3871e1'] },
	{ value: 'vscode', label: 'VS Code', light: ['#f8f8f8', '#005fb8'], dark: ['#181818', '#0078d4'] },
	{ value: 'vscode-2026', label: 'VS Code 2026', light: ['#fafafd', '#0069cc'], dark: ['#191a1b', '#297aa0'] },
	{ value: 'claude', label: 'Claude', light: ['#ffffff', '#c96442'], dark: ['#191919', '#d97757'] },
	{ value: 'github', label: 'GitHub', light: ['#f6f8fa', '#1f883d'], dark: ['#010409', '#238636'] },
	{ value: 'catppuccin', label: 'Catppuccin', light: ['#e6e9ef', '#8839ef'], dark: ['#181825', '#cba6f7'] },
	{ value: 'zed', label: 'Zed', light: ['#fafafa', '#5c78e2'], dark: ['#282c33', '#74ade8'] },
	{ value: 'ayu', label: 'Zed (Ayu)', light: ['#fcfcfc', '#3b9ee5'], dark: ['#242835', '#72cffe'] },
	{ value: 'monokai', label: 'Monokai', light: ['#e1e1e1', '#3c8600'], dark: ['#1e1e1e', '#a4e400'] },
	{ value: 'win98', label: 'Windows 98', light: ['#c0c0c0', '#000080'], dark: ['#2d2d30', '#8ab4f8'] },
	{ value: 'cats', label: 'Cats', light: ['#fbeedd', '#b04a0c'], dark: ['#17161f', '#ffb35c'] },
	{ value: 'weeb', label: 'Weeb', light: ['#ffeaf4', '#d6297f'], dark: ['#150b2b', '#ff6ec0'] }
];

// with those of the user, CSS files on the server (data.themes)
export const allThemes = (own) => [...themes, ...own.map((t) => ({ value: `custom/${t.name}`, label: t.name.slice(0, -4) }))];

// the theme that a list only shows while the mouse is on it, null = the chosen one. showTheme() without one goes back to that
export const peek = $state({ theme: null });
export function showTheme(value = null) {
	peek.theme = value;
	value ??= theme.current || 'default';
	document.documentElement.dataset.theme = value === 'default' ? '' : value;
}

// locale for Intl (null = formatted by hand), first day of the week (0 = Sunday, 1 = Monday)
// and how the hour is written (04:00 vs 4:00 AM)
export const regions = {
	de: { locale: 'de-DE', weekStart: 1, hour: '2-digit' },
	uk: { locale: 'en-GB', weekStart: 1, hour: '2-digit' },
	us: { locale: 'en-US', weekStart: 0, hour: 'numeric' },
	iso: { locale: null, weekStart: 1 }
};

function stored() {
	try {
		const p = JSON.parse(localStorage.getItem(KEY) ?? '{}');
		return { region: regions[p.region] ? p.region : defaults.region, sort: /^-?(name|address|boot|next)$/.test(p.sort) ? p.sort : defaults.sort };
	} catch {
		return { ...defaults };
	}
}

export const prefs = $state(typeof localStorage === 'undefined' ? { ...defaults } : stored());

export function setPref(key, value) {
	prefs[key] = value;
	try {
		localStorage.setItem(KEY, JSON.stringify(prefs));
	} catch {
		// private mode etc.: it just isn't remembered
	}
}

// the chosen region, undefined = auto (the browser decides)
export const region = () => regions[prefs.region];

// first day of the week as the calendar wants it: 0 = Sunday, 1 = Monday
export const weekStartsOn = () => region()?.weekStart ?? browserWeekStart;

// from the browser's region (Intl weekInfo: 1 = Monday ... 7 = Sunday); where that's not
// supported, Sunday for the regions that start with it and Monday for the rest
export const browserWeekStart = (() => {
	try {
		const locale = new Intl.Locale(navigator.language);
		const info = locale.getWeekInfo?.() ?? locale.weekInfo;
		if (info?.firstDay) return info.firstDay % 7;
		const r = locale.maximize().region;
		return ['US', 'CA', 'MX', 'BR', 'JP', 'KR', 'TW', 'IL', 'PH', 'IN', 'ZA'].includes(r) ? 0 : 1;
	} catch {
		return 1;
	}
})();
