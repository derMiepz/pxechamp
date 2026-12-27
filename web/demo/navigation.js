// $app/navigation for the pages of the web UI: their addresses begin at /
import { base } from 'virtual:demo-base';
import * as real from '$app/navigation';

export * from '$app/navigation';
export const goto = (to, options) => real.goto(typeof to === 'string' && to.startsWith('/') ? base + to : to, options);
