// it is on the page Windows now
import { redirect } from '@sveltejs/kit';

export const load = () => redirect(308, '/images/windows');
