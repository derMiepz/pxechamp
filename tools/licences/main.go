// Command licences writes THIRD-PARTY-GO.txt, the licence texts of the Go standard library and of
// the Go modules in the binary, and their table in THIRD-PARTY.md. After a tool of vmchamp.
//
//	go run ./tools/licences
//
// Run it after every change of go.mod: the test here fails until then.
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	textFile  = "THIRD-PARTY-GO.txt"
	tableFile = "THIRD-PARTY.md"
	begin     = "<!-- go-modules: made by go run ./tools/licences, do not edit -->\n"
	end       = "<!-- end go-modules -->\n"
	rule      = "================================================================================\n"
)

// what a module ships: licences, and the notices that go along with them
var licenceFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|copyright|patents|attrib)`)

// the file that names the licence of a module; the others are of parts in it
var mainFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying)(\.txt|\.md)?$`)

type module struct{ path, version, dir, licence, text string }

func main() {
	log.SetFlags(0)
	files, err := generate(".")
	if err != nil {
		log.Fatal(err)
	}
	for name, b := range files {
		if err := os.WriteFile(name, b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

// generate returns the new content of both files; root is the root of the repository.
func generate(root string) (map[string][]byte, error) {
	mods, err := modules(root)
	if err != nil {
		return nil, err
	}
	md, err := os.ReadFile(filepath.Join(root, tableFile))
	if err != nil {
		return nil, err
	}
	before, rest, ok := strings.Cut(string(md), begin)
	_, after, ok2 := strings.Cut(rest, end)
	if !ok || !ok2 {
		return nil, fmt.Errorf("%s has lost the marks of the table", tableFile)
	}
	table := "\n| Module | Version | Licence |\n|---|---|---|\n"
	text := "The licence texts of the Go standard library and of the Go modules in the binary of PXEChamp.\n" +
		"Made by go run ./tools/licences, do not edit. THIRD-PARTY.md lists the rest.\n"
	for _, m := range mods {
		table += fmt.Sprintf("| %s | %s | %s |\n", m.path, m.version, m.licence)
		text += fmt.Sprintf("\n%s%s %s\nLicence: %s\n%s%s", rule, m.path, m.version, m.licence, rule, m.text)
	}
	return map[string][]byte{textFile: []byte(text), tableFile: []byte(before + begin + table + "\n" + end + after)}, nil
}

// modules lists the standard library and what the release builds link.
func modules(root string) ([]module, error) {
	var lines []string
	for _, arch := range []string{"amd64", "arm64"} {
		cmd := exec.Command("go", "list", "-deps",
			"-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", ".")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		lines = append(lines, strings.Fields(strings.ReplaceAll(string(out), "\t", "|"))...)
	}
	slices.Sort(lines)

	cmd := exec.Command("sh", "-c", "go list -m -f 'std|go{{.GoVersion}}|'; go env GOROOT")
	cmd.Dir = root
	std, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list -m: %w", err)
	}
	ours := "github.com/softwarity/smbserver|0.1.2, changed: internal/smb|" + filepath.Join(root, "internal/smb") // a copy, no module
	lines = append([]string{strings.ReplaceAll(strings.TrimSpace(string(std)), "\n", ""), ours}, slices.Compact(lines)...)

	var mods []module
	for _, l := range lines {
		f := strings.Split(l, "|")
		m := module{path: f[0], version: f[1], dir: f[2]}
		if err := m.read(); err != nil {
			return nil, err
		}
		mods = append(mods, m)
	}
	return mods, nil
}

func (m *module) read() error {
	files, err := os.ReadDir(m.dir)
	if err != nil {
		return err
	}
	for _, f := range files {
		if !f.Type().IsRegular() || !licenceFile.MatchString(f.Name()) || strings.HasSuffix(f.Name(), ".go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(m.dir, f.Name()))
		if err != nil {
			return err
		}
		if mainFile.MatchString(f.Name()) {
			m.licence = classify(string(b))
		}
		m.text += fmt.Sprintf("\n----- %s -----\n\n%s\n", f.Name(), strings.TrimSpace(strings.ReplaceAll(string(b), "\r", "")))
	}
	if m.licence == "" {
		return fmt.Errorf("%s %s: no licence that this tool knows in %s. Read it: may it go together with GPL 3? Then add it to classify", m.path, m.version, m.dir)
	}
	return nil
}

// classify names the licences in a text, "" when it knows none.
func classify(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	var names []string
	for _, l := range []struct{ name, words string }{
		{"Apache-2.0", "www.apache.org/licenses/"},
		{"MIT", "Permission is hereby granted, free of charge, to any person obtaining a copy"},
		{"BSD-3-Clause", "endorse or promote products derived from this software"},
		{"BSD-2-Clause", "Redistribution and use in source and binary forms"},
	} {
		if strings.Contains(text, l.words) && !(l.name == "BSD-2-Clause" && slices.Contains(names, "BSD-3-Clause")) {
			names = append(names, l.name)
		}
	}
	return strings.Join(names, " AND ")
}
