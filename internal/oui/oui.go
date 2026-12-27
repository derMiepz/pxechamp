// Package oui names the maker of a network card by its MAC address.
package oui

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strings"
)

// oui.txt.gz has one line per block of addresses, sorted: "BC2411 Proxmox". See README.md.
//
//go:generate ../../scripts/oui.sh
//go:embed oui.txt.gz
var list []byte

// Makers returns the makers of the MACs (aa:bb:cc:dd:ee:ff), those it knows. It reads the list
// once from start to end and keeps nothing: ask for several at once, and remember the answer.
func Makers(macs []string) map[string]string {
	makers, want := map[string]string{}, map[string][]string{}
	for _, mac := range macs {
		hex := strings.ToUpper(strings.ReplaceAll(mac, ":", ""))
		switch {
		case len(hex) != 12:
		case strings.HasPrefix(hex, "525400"):
			makers[mac] = "QEMU"
		case strings.Contains("2367ABEF", hex[1:2]): // locally administered: made up
		default:
			for _, n := range []int{6, 7, 9} { // blocks of 24, 28 and 36 bits
				want[hex[:n]] = append(want[hex[:n]], mac)
			}
		}
	}
	if len(want) == 0 {
		return makers
	}
	z, err := gzip.NewReader(bytes.NewReader(list))
	if err != nil {
		return makers
	}
	for s := bufio.NewScanner(z); s.Scan(); {
		prefix, name, _ := bytes.Cut(s.Bytes(), []byte(" "))
		for _, mac := range want[string(prefix)] {
			makers[mac] = string(name) // a smaller block comes after the one around it
		}
	}
	return makers
}
