// The part of the page that the keyboard of a phone leaves free, while open() says yes: { style } has it as
// --free (the height) and --free-top, for a dialog that has to stay in sight. Not while zoomed in.
export function freeSpace(open) {
	let style = $state('');
	$effect(() => {
		const v = window.visualViewport;
		if (!open() || !v) return;
		const fit = () => v.scale < 1.01 && (style = `--free: ${v.height}px; --free-top: ${v.offsetTop}px`);
		fit();
		v.addEventListener('resize', fit);
		v.addEventListener('scroll', fit);
		return () => {
			v.removeEventListener('resize', fit);
			v.removeEventListener('scroll', fit);
		};
	});
	return {
		get style() {
			return style;
		}
	};
}
