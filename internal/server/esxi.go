package server

import (
	"bytes"
	"io"
	"io/fs"
	"regexp"
	"strings"

	"github.com/wubbl0rz/pxechamp/internal/isofs"
)

// VMware ESXi starts over HTTP as its guide says ("Boot the ESXi Installer by Using iPXE and HTTP"): its boot
// loader for UEFI gets the address of boot.cfg, and that names the address of the files. The loader for
// BIOS (mboot.c32) needs COMBOOT, which our iPXE does not have: there the ISO starts like a CD, and its own
// ISOLINUX loads it.

const (
	esxiLoader = "efi/boot/bootx64.efi"
	esxiConfig = "boot.cfg"
)

var (
	esxiModules = regexp.MustCompile(`(?m)^modules=.*\.v00\b`)
	esxiBuild   = regexp.MustCompile(`(?m)^build=(\d+\.\d+\.\d+)`)
)

// readESXi returns the version of the ESXi in an ISO, and whether there is one.
func readESXi(img fs.FS) (version string, ok bool) {
	b := readSmall(img, esxiConfig)
	if !esxiModules.Match(b) || !exists(img, esxiLoader) {
		return "", false
	}
	if m := esxiBuild.FindSubmatch(b); m != nil {
		version = string(m[1])
	}
	return version, true
}

func readSmall(img fs.FS, name string) []byte {
	name, st := findFile(img, name)
	if st == nil || !st.Mode().IsRegular() {
		return nil
	}
	f, err := img.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
	return b
}

func esxiScript(cd *isoCD) string {
	s := ""
	if cd != nil {
		s = "iseq ${platform} pcbios && sanboot " + cd.BIOS + " ||\n"
	}
	return s + "iseq ${platform} efi || goto failed\nkernel --timeout 60000 {{.URL}}/" + esxiLoader + " -c {{.URL}}/" + esxiConfig + " || goto failed\nboot || goto failed\n"
}

// esxiFS is an ISO of ESXi for a machine that loads it from url. Upper and lower case are alike: boot.cfg
// writes the names in another way than the ISO.
type esxiFS struct {
	fs.FS
	url string
}

func (e esxiFS) Open(name string) (fs.File, error) {
	if name == esxiConfig {
		b := esxiBootConfig(readSmall(e.FS, name), e.url)
		return isofs.File(name, bytes.NewReader(b)), nil
	}
	if real, st := findFile(e.FS, name); st != nil {
		name = real
	}
	return e.FS.Open(name)
}

// esxiBootConfig changes boot.cfg for the network: prefix= says where the files are, their names start
// without a slash, and the installer does not look for a CD.
func esxiBootConfig(b []byte, url string) []byte {
	out := []string{"prefix=" + url}
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n") {
		key, v, ok := strings.Cut(l, "=")
		switch {
		case ok && key == "prefix":
			continue
		case ok && (key == "kernel" || key == "modules"):
			files := strings.Fields(v)
			for i := range files {
				files[i] = strings.TrimLeft(files[i], "/")
			}
			l = key + "=" + strings.Join(files, " ")
		case ok && key == "kernelopt":
			var opts []string
			for _, o := range strings.Fields(v) {
				if o != "cdromBoot" {
					opts = append(opts, o)
				}
			}
			l = key + "=" + strings.Join(opts, " ")
		}
		out = append(out, l)
	}
	return []byte(strings.Join(out, "\n"))
}
