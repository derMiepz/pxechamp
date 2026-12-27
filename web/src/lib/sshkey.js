// What the page itself knows of SSH keys, everything else says the server (newSSHKey in install.go). A private key
// never leaves the browser.
export const isPrivate = (text) => /PRIVATE KEY|^\s*PuTTY-User-Key-File/.test(text);
export const privateText = 'This is the private key. Take the public one, from the file that ends in .pub.';
export const noKeyText = 'This file is not a public key.';
// the text of a file that may be a key, '' = it is too large for one
export const readKey = async (file) => (file.size < 20_000 ? (await file.text()).trim() : '');
// a key without its comment, and that: [key, name]. More than one line stays as it is
export function splitKey(text) {
	const words = text.trim().split(/\s+/);
	if (text.trim().includes('\n') || !/^(ssh|ecdsa|sk)-/.test(words[0])) return [text, ''];
	return [words.slice(0, 2).join(' '), words.slice(2).join(' ')];
}
