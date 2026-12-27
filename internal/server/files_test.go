package server

import (
	"os"
	"testing"
)

// programMemory is what the program takes for a password.
var programMemory uint32

// The tests run in the top folder of the repo, and take from there what the program has in it.
func TestMain(m *testing.M) {
	if err := os.Chdir("../.."); err != nil {
		panic(err)
	}
	useFiles(os.DirFS("."))
	programMemory, argonMemory = argonMemory, 64 // nearly every test logs in
	m.Run()
}
