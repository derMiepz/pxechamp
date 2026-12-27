// Drops a file on the screen of a machine as its page does (DropFile.svelte): node drop.mjs COOKIES MAC NAME FILE [BYTES]
// prints the last answer as JSON. BYTES: the connection breaks off after so many.
import fs from 'node:fs';

const [cookies, mac, name, file, cut = Infinity] = process.argv.slice(2);
const cookie = fs.readFileSync(cookies, 'utf8').split('\n').map((l) => l.split('\t')).filter((f) => f.length === 7).map((f) => f[5] + '=' + f[6]).join('; ');
const data = fs.readFileSync(file);
const ws = new WebSocket(`ws://10.99.0.2:7930/api/clients/${mac}/file?${new URLSearchParams({ name, size: data.length })}`, { headers: { cookie } });
let sent = 0, last = null;
ws.onmessage = (ev) => {
	last = JSON.parse(ev.data);
	if (last.done >= cut) process.exit();
	while (sent < data.length && sent - last.done < 1 << 20) ws.send(data.subarray(sent, (sent += 1 << 15)));
};
ws.onclose = () => console.log(JSON.stringify(last));
