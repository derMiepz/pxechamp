// The files for the UEFI Shell and for FreeDOS, for their pages.
import { api } from '#lib/api.js';
import { bytes } from '#lib/format.js';
import { uploader } from '#lib/uploads.svelte.js';

export const canUnpack = (name) => /\.(zip|tar|tar\.gz|tgz)$/i.test(name);

// who gets them: "The shell". limit: bytes of all files together, those that can be unpacked do not count
function toolFiles(path, who, limit = Infinity) {
	const box = $state({ path, who, files: null }); // { name, size, problem, folder, dos }
	box.load = async () => (box.files = await api.get(path));

	// the server says the same: before a large file is on its way
	function refuse(file) {
		if (!/^[A-Za-z0-9_][A-Za-z0-9._+-]{0,99}$/.test(file.name)) return 'was not added: only letters, digits and ._+- in the name, no spaces';
		if (!file.size) return 'is empty';
		if (box.files?.some((f) => f.name.toLowerCase() === file.name.toLowerCase())) return 'is there already: delete it first';
		const others = canUnpack(file.name) ? [] : [...(box.files ?? []).filter((f) => !f.problem), ...uploads.list].filter((f) => !canUnpack(f.name));
		if (others.reduce((n, f) => n + f.size, file.size) > limit) return `was not added: ${who} gets at most ${bytes(limit).replace('.0', '')} together`;
		return '';
	}
	const uploads = uploader({ path, refuse, done: box.load });
	return Object.assign(box, { uploads: uploads.list, add: uploads.add, cancel: uploads.cancel });
}

export const shell = toolFiles('/uefi-shell', 'The shell');
export const dos = toolFiles('/freedos', 'DOS', 100 * 2 ** 20);
