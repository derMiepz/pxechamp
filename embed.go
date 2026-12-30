package main

import "embed"

// files is what the program has in it. go:embed does not reach upwards, so that is here and not in internal/server.
//
//go:embed all:web/build entries plugins skill/SKILL.md splash/*.png packaging/pxechamp.asc
//go:embed watcher/dropbear watcher/pxechamp-screen watcher/pxechamp-screen.exe.gz
//go:embed windows/drivers.xml windows/microsoft-root-2011.pem windows/pxechamp.cmd windows/wimboot windows/unattend.xml windows/winpeshl.ini windows/zones
var files embed.FS
