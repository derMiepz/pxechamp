// the QR code at the machine leads here: a short address keeps it small
import { redirect } from '@sveltejs/kit';

export const load = ({ params }) => redirect(307, `/clients/${params.mac.toLowerCase()}#quick-install`);
