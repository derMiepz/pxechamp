// $app/state for the pages of the web UI: their addresses begin at /
import { base } from 'virtual:demo-base';
import { navigating, page as real, updated } from '$app/state';

export { navigating, updated };
export const page = {
	get url() {
		const u = new URL(real.url);
		u.pathname = u.pathname.slice(base.length) || '/';
		return u;
	},
	get params() {
		return real.params;
	},
	get route() {
		return real.route;
	},
	get status() {
		return real.status;
	}
};
