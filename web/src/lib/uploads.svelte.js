// Uploads of files that somebody drops on a page. They go on while one looks at other pages, one after the other.
import { toast } from 'svelte-sonner';
import { api } from '#lib/api.js';
import { bytes } from '#lib/format.js';
import { forget, measure } from '#lib/speed.svelte.js';
import { data, load } from '#lib/store.svelte.js';

// path: of the API, the name of the file comes behind it. refuse(file): why not, as in "x.iso is not an ISO", '' = take it
// done(name): it is there. list: { name, size, done, file }, the first one runs
export function uploader({ path, refuse, done }) {
	const list = $state([]);
	let abort = null;

	function add(files) {
		const idle = !list.length;
		let free = data.about.free - list.reduce((n, u) => n + u.size - u.done, 0);
		for (const file of files) {
			const why = refuse(file) || (list.some((u) => u.name === file.name) ? 'is there already' : '');
			if (why) toast.error(`${file.name} ${why}`);
			else if (file.size > free) toast.error(`${file.name} needs ${bytes(file.size)}, only ${bytes(Math.max(free, 0))} are free`);
			else {
				free -= file.size;
				list.push({ name: file.name, size: file.size, done: 0, file });
			}
		}
		if (idle) next();
	}

	function cancel(name) {
		if (list[0]?.name === name) abort?.abort();
		else list.splice(list.findIndex((u) => u.name === name), 1);
	}

	async function next() {
		while (list.length) {
			const u = list[0];
			abort = new AbortController();
			try {
				await api.send(`${path}/${encodeURIComponent(u.name)}`, u.file, (n) => ((u.done = n), measure(`upload ${u.name}`, n)), abort.signal);
				await done(u.name);
			} catch (e) {
				if (e.name !== 'AbortError' && e.status !== 401) toast.error(`${u.name} was not added`, { description: e.message });
			}
			forget(`upload ${u.name}`);
			await load().catch(() => {});
			list.shift();
		}
	}

	globalThis.addEventListener?.('beforeunload', (ev) => list.length && ev.preventDefault());
	return { list, add, cancel };
}
