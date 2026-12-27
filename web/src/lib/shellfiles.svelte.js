// The files for the UEFI Shell, for its page.
import { api } from '#lib/api.js';
import { uploader } from '#lib/uploads.svelte.js';

export const shell = $state({ files: null }); // { name, size, problem, folder }
export const loadShell = async () => (shell.files = await api.get('/uefi-shell'));

// the server says the same: before a large file is on its way
function refuse(file) {
	if (!/^[A-Za-z0-9_][A-Za-z0-9._+-]{0,99}$/.test(file.name)) return 'was not added: only letters, digits and ._+- in the name, no spaces';
	if (!file.size) return 'is empty';
	return shell.files?.some((f) => f.name.toLowerCase() === file.name.toLowerCase()) ? 'is there already: delete it first' : '';
}
export const { list: uploads, add: addFiles, cancel: cancelUpload } = uploader({ path: '/uefi-shell', refuse, done: loadShell });
