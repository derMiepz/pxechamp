package server

import (
	"bufio"
	"bytes"
	"debug/elf"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ulikunitz/xz"
)

// packModules writes the kernel modules in the Debian packages of dir (*.udeb) into the archive out, for the
// initramfs, with the lists that modprobe reads. So the machine unpacks no packages and needs no depmod. The
// modules stay as they are, packed one by one: the machine unpacks only those that it loads.
func packModules(dir, out string) error {
	debs, err := filepath.Glob(filepath.Join(dir, "*.udeb"))
	if err != nil {
		return err
	}
	type module struct {
		file  string
		needs []string
	}
	var files []cpioFile
	var names []string
	var aliases bytes.Buffer
	modules, base := map[string]module{}, ""
	add := func(name string, mode int, data []byte) {
		files = append(files, cpioFile{name, mode, len(files) + 1, data})
	}
	dirs := map[string]bool{".": true}
	var folder func(name string)
	folder = func(name string) {
		if !dirs[name] {
			folder(path.Dir(name))
			dirs[name] = true
			add(name, 0o040755, nil)
		}
	}
	for _, deb := range debs {
		if err := readDeb(deb, func(name string, r io.Reader, _ int64) error {
			name = strings.TrimPrefix(path.Clean("/"+name), "/")
			name = strings.TrimPrefix(name, "usr/")
			if !strings.HasSuffix(name, ".ko.xz") {
				return nil
			}
			b, err := io.ReadAll(r)
			if err != nil {
				return err
			}
			info, err := moduleInfo(b)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			base = strings.Join(strings.Split(name, "/")[:3], "/") // lib/modules/VERSION
			m, id := module{file: strings.TrimPrefix(name, base+"/")}, moduleName(strings.TrimSuffix(path.Base(name), ".ko.xz"))
			for _, line := range info {
				if v, ok := strings.CutPrefix(line, "alias="); ok {
					fmt.Fprintf(&aliases, "alias %s %s\n", v, id)
				} else if v, ok := strings.CutPrefix(line, "depends="); ok && v != "" {
					m.needs = strings.Split(moduleName(v), ",")
				}
			}
			names, modules[id] = append(names, id), m
			folder(path.Dir(name))
			add(name, 0o100644, b)
			return nil
		}); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(deb), err)
		}
	}
	if len(names) == 0 {
		return fmt.Errorf("no kernel modules in the packages")
	}
	// all that a module needs, also indirectly: modprobe loads them from the end of the line to its start
	var deps bytes.Buffer
	for _, id := range names {
		var all []string
		seen := map[string]bool{}
		var visit func(id string)
		visit = func(id string) {
			m, ok := modules[id]
			if seen[id] || !ok { // not there: built in
				return
			}
			seen[id] = true
			for _, n := range m.needs {
				visit(n)
			}
			all = append(all, m.file)
		}
		visit(id)
		slices.Reverse(all)
		fmt.Fprintf(&deps, "%s: %s\n", all[0], strings.Join(all[1:], " "))
	}
	add(base+"/modules.dep", 0o100644, deps.Bytes())
	add(base+"/modules.alias", 0o100644, aliases.Bytes())
	return os.WriteFile(out, cpio(files...), 0o644)
}

// moduleName: the kernel makes no difference between - and _.
func moduleName(s string) string { return strings.ReplaceAll(s, "-", "_") }

// moduleInfo returns what a module (.ko.xz) says about itself: "alias=pci:...", "depends=mii,libphy".
func moduleInfo(packed []byte) ([]string, error) {
	z, err := xz.NewReader(bufio.NewReader(bytes.NewReader(packed)))
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(z)
	if err != nil {
		return nil, err
	}
	f, err := elf.NewFile(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	s := f.Section(".modinfo")
	if s == nil {
		return nil, nil
	}
	info, err := s.Data()
	return strings.Split(string(info), "\x00"), err
}
