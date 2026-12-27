//go:build ignore

// Makes oui.txt.gz from the CSV files of the IEEE: go run gen.go FILE.csv... (scripts/oui.sh).
package main

import (
	"compress/gzip"
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"regexp"
	"slices"
	"strings"
)

// makers one meets most, by the start of their name
var known = []struct{ re, name string }{
	{`asustek`, "ASUS"},
	{`dell( inc| emc| technologies|$)`, "Dell"},
	{`giga-byte( tech|$)`, "Gigabyte"},
	{`hewlett packard enterprise`, "HPE"},
	{`hewlett packard|hp inc`, "HP"},
	{`intel corp`, "Intel"},
	{`lenovo\b`, "Lenovo"},
	{`micro-star`, "MSI"},
	{`microsoft\b`, "Microsoft"},
	{`proxmox`, "Proxmox"},
	{`raspberry pi`, "Raspberry Pi"},
	{`realtek`, "Realtek"},
	{`super micro`, "Supermicro"},
	{`vmware`, "VMware"},
}

var (
	brackets = regexp.MustCompile(`\s*\([^)]*\)?\s*`)
	// the legal form at the end, as often as there is one: "Co., Ltd."
	legal = regexp.MustCompile(`(?i)[\s,.&]+(gmbh( & co\.? kg)?|mbh|ltda?|limited|inc|incorporated|corp|corporation|corporate|co|company|llc|l\.l\.c|plc|pty|pte|pvt|private|sdn\.? bhd|ag|kg|se|s\.?a|s\.?a\.?s|s\.?r\.?l|s\.?p\.?a|s\.?l|b\.?v|n\.?v|a/s|aps|ab|as|oyj?|k\.?k|kft|s\.?r\.?o|spol|d\.?o\.?o|sp\.? z\.? ?o\.? ?o)[\s,.]*$`)
)

func short(name string) string {
	name = strings.Join(strings.Fields(strings.ReplaceAll(name, "，", ",")), " ")
	for _, k := range known {
		if regexp.MustCompile("(?i)^(" + k.re + ")").MatchString(name) {
			return k.name
		}
	}
	name, _, _ = strings.Cut(name, ", a Lenovo") // Motorola Mobility LLC, a Lenovo Company
	name = strings.TrimSpace(brackets.ReplaceAllString(name, " "))
	for {
		s := legal.ReplaceAllString(name, "")
		if s == name || s == "" {
			return strings.TrimRight(name, " ,.")
		}
		name = s
	}
}

func main() {
	log.SetFlags(0)
	var lines []string
	for _, file := range os.Args[1:] {
		f, err := os.Open(file)
		if err != nil {
			log.Fatal(err)
		}
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil {
			log.Fatal(file, ": ", err)
		}
		for _, r := range rows[1:] {
			prefix, name := strings.ToUpper(r[1]), short(r[2])
			// "Private" hides the maker; a block of the IEEE itself is split into smaller ones
			if name == "" || name == "Private" || name == "IEEE Registration Authority" || strings.Contains("2367ABEF", prefix[1:2]) {
				continue
			}
			lines = append(lines, prefix+" "+name)
		}
	}
	slices.Sort(lines)
	lines = slices.Compact(lines)
	out, err := os.Create("oui.txt.gz")
	if err != nil {
		log.Fatal(err)
	}
	z, _ := gzip.NewWriterLevel(out, gzip.BestCompression)
	fmt.Fprintln(z, strings.Join(lines, "\n"))
	if err := z.Close(); err != nil {
		log.Fatal(err)
	}
	log.Print(len(lines), " blocks")
}
