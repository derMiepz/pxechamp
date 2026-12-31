// browsers may know a zone by its old name (Asia/Calcutta), the list has the new one, or the other way round
const canonical = (timeZone) => {
	try {
		return new Intl.DateTimeFormat('en', { timeZone }).resolvedOptions().timeZone;
	} catch {
		return '';
	}
};

// that of the browser, by its name in the list, '' = it is not there
export function browserZone(zones) {
	const here = Intl.DateTimeFormat().resolvedOptions().timeZone;
	return zones.includes(here) ? here : (zones.find((z) => canonical(z) === here) ?? '');
}
