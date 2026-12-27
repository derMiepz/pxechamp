package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestUpToDate(t *testing.T) {
	files, err := generate("../..")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		if have, _ := os.ReadFile(filepath.Join("../..", name)); !bytes.Equal(have, want) {
			t.Errorf("%s is not that of the modules in go.mod: go run ./tools/licences", name)
		}
	}
}

// THIRD-PARTY-PROGRAMS.txt names the programs that its texts were collected for.
func TestPrograms(t *testing.T) {
	b, err := os.ReadFile("../../THIRD-PARTY-PROGRAMS.txt")
	if err != nil {
		t.Fatal(err)
	}
	files := regexp.MustCompile(`(?m)^([0-9a-f]{64})  (\S+)$`).FindAllStringSubmatch(string(b), -1)
	if len(files) == 0 {
		t.Fatal("no checksums in it")
	}
	for _, f := range files {
		if have, _ := os.ReadFile(filepath.Join("../..", f[2])); fmt.Sprintf("%x", sha256.Sum256(have)) != f[1] {
			t.Errorf("%s has changed: run scripts/sources.sh, it renews THIRD-PARTY-PROGRAMS.txt", f[2])
		}
	}
}

func TestClassify(t *testing.T) {
	for text, want := range map[string]string{
		"Permission is hereby granted, free of charge, to any person\nobtaining a copy of": "MIT",
		"Redistribution and use in source and binary forms, with or without":               "BSD-2-Clause",
		"GNU AFFERO GENERAL PUBLIC LICENSE":                                                "",
	} {
		if got := classify(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
