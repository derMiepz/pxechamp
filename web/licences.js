// Vite plugin: Vite lists the npm packages in the scripts in THIRD-PARTY-WEB.md (build.license). This
// adds those it does not see: the font, the styles, and the components copied from shadcn-svelte.
// THIRD-PARTY.txt has all licence texts of PXEChamp in one file, Settings links to it.
import { existsSync, readFileSync, readdirSync } from 'node:fs';

const packages = ['@fontsource-variable/fredoka', '@fontsource-variable/geist', '@fontsource-variable/geist-mono', 'shadcn-svelte', 'tailwindcss', 'tw-animate-css'];

const here = new URL('./', import.meta.url);
const info = (dir) => JSON.parse(readFileSync(new URL('package.json', dir)));
const text = (name, dir = new URL(`node_modules/${name}/`, here)) => {
	const { version, license } = info(dir);
	const files = readdirSync(dir).filter((f) => /^(LICEN[SC]E|COPYING|NOTICE|THIRD.PARTY.NOTICES)/i.test(f));
	if (!files.length && !license) throw new Error(`${name} has no licence`);
	return `\n## ${name} - ${version} (${license})\n\n${files.map((f) => readFileSync(new URL(f, dir), 'utf8')).join('\n')}`;
};

// Scalar comes as one finished script: all packages that it needs may be in it
function bundled(name, from = here, seen = new Map()) {
	let dir;
	for (let at = from; !existsSync(new URL('package.json', (dir = new URL(`node_modules/${name}/`, at)))); at = new URL('../', at))
		if (at.href === here.href) throw new Error(`${name} is not installed`);
	if (!seen.has(dir.href)) {
		seen.set(dir.href, text(name, dir));
		for (const d of Object.keys(info(dir).dependencies ?? {})) bundled(d, dir, seen);
	}
	return seen;
}

export const licences = {
	name: 'licences',
	enforce: 'post',
	generateBundle: {
		order: 'post',
		handler(_, bundle) {
			const web = bundle['THIRD-PARTY-WEB.md'];
			web.source += [...packages.map((name) => text(name)), ...bundled('@scalar/api-reference').values()].join('');
			const root = (name) => readFileSync(new URL(`../${name}`, import.meta.url), 'utf8');
			const all = [root('THIRD-PARTY.md'), root('LICENSE'), root('THIRD-PARTY-PROGRAMS.txt'), root('THIRD-PARTY-GO.txt'), web.source];
			this.emitFile({ type: 'asset', fileName: 'THIRD-PARTY.txt', source: all.join(`\n\n${'='.repeat(80)}\n\n`) });
		}
	}
};
