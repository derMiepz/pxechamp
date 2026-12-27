// Somebody who has the page of a machine open until stdin ends: node viewer.mjs COOKIES MAC. A line on stdin
// is a list of keys and moves for it, [["k",28,1],["k",28,0]]: codes of Linux, or places from 0 to 65535.
import readline from 'node:readline';
import { open } from './screen.mjs';

const [cookies, mac] = process.argv.slice(2);
const { ws, input } = open(cookies, mac, () => {});
ws.onclose = () => process.exit(1);
ws.onopen = async () => {
	for await (const l of readline.createInterface({ input: process.stdin })) input(...JSON.parse(l));
	process.exit();
};
