# The demo of the web UI

`scripts/demo.sh` builds it into `build/demo`: the web UI as it is, with a server that is made up in the page. Nothing goes over the network but its own files. `node web/demo/serve.js` shows it on 127.0.0.1:5190 as GitHub Pages would.

- `plugin.js` changes the build, `main.js` takes the place of `fetch`, `EventSource` and `WebSocket` for `/api`.
- `answers.js` has an answer for each route of `api.go`. `TestDemoRoutes` fails when one is missing: a new route needs one here, too.
- `machine.js` and `systems.js` are the machines and what runs on them, `made-up.js` who and what is there at first.
- `windows.js` draws the window of Windows Unattended. No picture and no logo of Microsoft in here.
- Each page is a file, as GitHub Pages has no fallback. `plugin.js` takes them from the routes; one with a part in [] needs its addresses there.
- The images come from `entries/` by themselves.

`recorded/` is from our own virtual machines: pictures of the live system of [Linux Mint](https://linuxmint.com) 27, and the text screens of its start, of SystemRescue and of the installer of [Debian](https://www.debian.org) 13. Their programs and artwork are free software of these projects, most of it under the GNU GPL. The addresses and MACs in it are those for examples.
