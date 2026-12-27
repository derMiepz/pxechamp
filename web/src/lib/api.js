// called on a 401 (logged out, session expired), the store shows the login then
export const auth = { onUnauthorized: () => {} };

// the login calls answer 401/403 for a wrong password or code: that's no lost session
const loginPaths = ['/auth', '/login', '/setup'];

// tiny fetch wrapper for the backend's JSON API (/api)
async function request(method, path, body) {
	const res = await fetch('/api' + path, {
		method,
		headers: body ? { 'Content-Type': 'application/json' } : {},
		body: body ? JSON.stringify(body) : undefined
	});
	if (!res.ok) {
		if (res.status === 401 && !loginPaths.includes(path)) auth.onUnauthorized();
		throw await problem(res);
	}
	return res.status === 204 ? null : res.json();
}

// errors are application/problem+json (RFC 9457). fields: what is wrong with a form, { name: text }
async function problem(res) {
	const text = await res.text();
	const err = new Error(text || res.statusText);
	err.status = res.status;
	try {
		const p = JSON.parse(text);
		err.message = p.detail || p.title || res.statusText;
		if (p.errors) err.fields = Object.fromEntries(p.errors.map((e) => [e.field, e.detail[0].toUpperCase() + e.detail.slice(1) + '.']));
	} catch {
		// not from PXEChamp, the text has to do
	}
	return err;
}

// a file as multipart form (field "file"), for the splash pictures
async function upload(path, file) {
	const form = new FormData();
	form.append('file', file);
	const res = await fetch('/api' + path, { method: 'POST', body: form });
	if (!res.ok) {
		if (res.status === 401) auth.onUnauthorized();
		throw await problem(res);
	}
	return res.json();
}

// a file as the body, however large. progress gets the bytes sent so far: fetch can not tell them
function send(path, file, progress, signal) {
	return new Promise((resolve, reject) => {
		const x = new XMLHttpRequest();
		x.upload.onprogress = (ev) => progress(ev.loaded);
		x.onload = async () => {
			if (x.status < 300) return resolve();
			if (x.status === 401) auth.onUnauthorized();
			reject(await problem(new Response(x.responseText, { status: x.status, statusText: x.statusText })));
		};
		x.onerror = () => reject(new Error('The connection broke off.'));
		x.onabort = () => reject(new DOMException('', 'AbortError'));
		signal.addEventListener('abort', () => x.abort());
		x.open('POST', '/api' + path);
		x.send(file);
	});
}

export const api = {
	upload,
	send,
	get: (path) => request('GET', path),
	post: (path, body) => request('POST', path, body),
	put: (path, body) => request('PUT', path, body),
	del: (path) => request('DELETE', path)
};
