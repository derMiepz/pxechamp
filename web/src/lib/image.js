// What the row and the page of an image say about its update. e: an entry as /api/v1/images has it.
import { bytes } from '#lib/format.js';
import { speedText } from '#lib/speed.svelte.js';

const phases = { uploading: 'Uploading', copying: 'Copying', waiting: 'Waiting', resolving: 'Checking', downloading: 'Downloading', 'extract-waiting': 'Waiting to extract', extracting: 'Extracting' };

// of a Windows in several languages these, each has a version of its own
export const versionText = (e) => (e.added?.length > 1 ? e.added.map((l) => l.name).join(', ') : e.version);
// what failed was there before: the image, or the language that its status is about
export const wasThere = (e) => !!(e.added?.find((l) => l.id === e.files) ?? e).version;

export const isBusy = (e) => e.status === 'updating' || e.status === 'queued';
export const percent = (e) => (isBusy(e) && e.progress?.total > 0 ? Math.floor((100 * e.progress.done) / e.progress.total) : null);

// "Downloading 45 % · 1.3 of 2.9 GiB · 45 MB/s", "Checking…". short: "Downloading 45 % of 2.9 GiB · 45 MB/s", for a line of a phone
export function progressText(e, short) {
	if (e.status === 'queued') return 'Waiting for its update';
	const phase = phases[e.progress?.phase] ?? 'Updating';
	const speed = ['downloading', 'uploading'].includes(e.progress?.phase) ? speedText(e.files ?? e.id) : '';
	if (percent(e) == null) return `${phase}…${speed}`;
	if (short) return `${phase} ${percent(e)} % of ${bytes(e.progress.total).replace(/(\d{3})\.\d/, '$1')}${speed}`;
	const [done, total] = [e.progress.done, e.progress.total].map((n) => bytes(n).split(' '));
	return `${phase} ${percent(e)} % · ${done[1] === total[1] ? done[0] : done.join(' ')} of ${total.join(' ')}${speed}`;
}
