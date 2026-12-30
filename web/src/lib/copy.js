// copies text, also without https, where the browser has no navigator.clipboard. It says whether that worked
export function copy(text) {
	const before = document.activeElement;
	const inside = [...document.querySelectorAll('[role=dialog]')].at(-1) ?? document.body; // an open dialog takes the focus back
	const box = inside.appendChild(document.createElement('textarea'));
	box.value = text;
	box.readOnly = true; // no keyboard of a phone
	box.style.cssText = 'position: fixed; opacity: 0; font-size: 16px'; // a phone zooms in on less
	box.select();
	const done = document.execCommand('copy');
	box.remove();
	before?.focus();
	return done;
}
