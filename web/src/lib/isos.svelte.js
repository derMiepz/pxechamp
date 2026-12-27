// ISOs that somebody drops on the page Images.
import { toast } from 'svelte-sonner';
import { goto } from '$app/navigation';
import { api } from '#lib/api.js';
import { data, load } from '#lib/store.svelte.js';
import { uploader } from '#lib/uploads.svelte.js';

const refuse = (file) => (!/\.iso$/i.test(file.name) ? 'is not an ISO' : data.isos.some((i) => i.file === file.name) ? 'is there already' : '');
export const { list: uploads, add: addISOs, cancel: cancelUpload } = uploader({ path: '/isos', refuse, done: tell });

// the server loads the ISO itself, also when this page is closed
export async function addLink(url) {
	const { file } = await api.post('/isos', { url });
	await load().catch(() => {});
	tell(file);
}

// says what an ISO is once PXEChamp has looked into it
function tell(name) {
	let since = Date.now(), seen = false;
	const timer = setInterval(() => {
		const iso = data.isos.find((i) => i.file === name);
		if (iso?.state === 'loading') since = Date.now();
		if (iso && !['loading', 'copying', 'checking'].includes(iso.state)) {
			if (iso.state === 'ok') toast.success(`${iso.name} is in the boot menu`, { description: iso.text, action: { label: 'Open', onClick: () => goto(`/images/${iso.id}`) } });
			else toast.error(iso.name, { description: iso.text, duration: Infinity, closeButton: true });
		} else if ((iso || !seen) && Date.now() - since < 10 * 60_000) return void (seen ||= !!iso); // seen and gone: canceled
		clearInterval(timer);
	}, 500);
}
