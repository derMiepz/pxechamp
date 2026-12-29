// The drivers for Windows, for their page.
import { toast } from 'svelte-sonner';
import { api } from '#lib/api.js';
import { uploader } from '#lib/uploads.svelte.js';

// packs: of the server. ask: the archives that have just come, to be unpacked or not
export const drivers = $state({ packs: null, ask: [] });
export const loadDrivers = async () => (drivers.packs = await api.get('/drivers'));

const archive = /\.(cab|zip)$/i;

// the server says the same: before a large file is on its way
function refuse(file) {
	const isFolder = file instanceof FormData;
	if (!isFolder && /\.(exe|msi)$/i.test(file.name)) return 'is an installer, that does not work. Take the .cab from the Microsoft Update Catalog';
	if (!isFolder && !archive.test(file.name)) return 'was not added: only .cab, .zip or a folder with an .inf file';
	if (!file.size) return 'is empty';
	if (file.size > 2 ** 30) return 'is larger than 1 GB';
	const folder = (name) => name.replace(archive, '').toLowerCase();
	return drivers.packs?.some((p) => !p.own && folder(p.name) === folder(file.name)) ? 'is there already: delete it first' : '';
}
async function done(name) {
	const packs = await loadDrivers();
	if (packs.some((p) => p.archive && p.name === name)) drivers.ask.push(name);
}
const { list, add, cancel } = uploader({ path: '/drivers', refuse, done });
export { list as uploads, cancel as cancelUpload };

// files: [path, File]. They go as a form that looks like a file to the uploader
function folder(name, files) {
	const form = new FormData();
	form.name = name;
	form.size = 0;
	for (const [path, file] of files) {
		form.append(encodeURIComponent(path), file);
		form.size += file.size;
	}
	return form;
}

// Single files that belong to a driver become a folder with the name of the .inf file
export function addFiles(files) {
	const inf = files.find((f) => /\.inf$/i.test(f.name));
	const packed = files.filter((f) => !inf || archive.test(f.name));
	const rest = files.filter((f) => !packed.includes(f));
	add(inf ? [...packed, folder(inf.name.slice(0, -4), rest.map((f) => [f.name, f]))] : packed);
}

// from the picker for a folder
export function addFolder(files) {
	if (files.length) add([folder(files[0].webkitRelativePath.split('/')[0], files.map((f) => [f.webkitRelativePath.split('/').slice(1).join('/'), f]))]);
}

// what somebody drops: files, and folders with all that is in them
export async function addDropped(files, entries) {
	addFiles(files.filter((_, i) => !entries[i]?.isDirectory));
	for (const entry of entries.filter((e) => e?.isDirectory)) {
		try {
			const found = await filesIn(entry);
			if (found.length) add([folder(entry.name, found)]);
			else toast.error(`${entry.name} is empty`);
		} catch {
			toast.error(`${entry.name} can't be read`);
		}
	}
}
async function filesIn(dir, path = '') {
	const reader = dir.createReader(), found = [];
	for (let part; (part = await new Promise((ok, fail) => reader.readEntries(ok, fail))).length; ) { // at most 100 at once
		for (const e of part) {
			if (e.isDirectory) found.push(...(await filesIn(e, `${path}${e.name}/`)));
			else found.push([path + e.name, await new Promise((ok, fail) => e.file(ok, fail))]);
		}
	}
	return found;
}
