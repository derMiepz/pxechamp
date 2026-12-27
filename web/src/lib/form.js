// Forms whose errors stand at their fields: errors is { field: text }, as the server names them.
import { tick } from 'svelte';
import { toast } from 'svelte-sonner';

// runs an action: null when it worked, else the errors. What belongs to no field is a toast
export async function submit(action) {
	try {
		await action();
		return null;
	} catch (e) {
		if (e.fields) return e.fields;
		if (e.status !== 401) toast.error(e.message); // 401: the login shows instead
		return {};
	}
}

// the focus goes to the first field with an error
export async function focusError(form) {
	await tick();
	form?.querySelector('[aria-invalid=true]')?.focus();
}

// for names and code: the browser neither fills in nor corrects
export const plain = { autocomplete: 'off', autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false' };
