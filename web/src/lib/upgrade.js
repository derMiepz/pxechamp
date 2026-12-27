// The upgrade of PXEChamp from here (Upgrade.svelte): the page waits for the new version and says that it runs.
import { toast } from 'svelte-sonner';
import { updated } from '$app/state';
import { api } from '#lib/api.js';

const KEY = 'pxechamp-upgrade'; // the version before, or "reloaded": the page is the one of the new version already

export async function upgrade(from) {
	await api.post('/upgrade');
	sessionStorage.setItem(KEY, from);
}

// called with the version of the server each time the page loads its state
export async function arrived(version) {
	const from = sessionStorage.getItem(KEY);
	if (!from || from === version) return;
	sessionStorage.removeItem(KEY);
	if (from !== 'reloaded' && (await updated.check().catch(() => false))) {
		sessionStorage.setItem(KEY, 'reloaded');
		location.reload();
	} else toast.success(`PXEChamp ${version} is running`);
}
