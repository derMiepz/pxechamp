package server

import "io/fs"

// embeddedFiles are the files of the repo that the program has in it (embed.go in the top folder), by their place there.
var embeddedFiles fs.FS

func useFiles(files fs.FS) {
	embeddedFiles = files
	webFS = mustSub(files, "web/build")
	releaseKey = embedded("packaging/pxechamp.asc")
}

func embedded(name string) []byte {
	b, err := fs.ReadFile(embeddedFiles, name)
	if err != nil {
		panic(err) // embed.go lacks it
	}
	return b
}
