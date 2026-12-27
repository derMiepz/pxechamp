package oui

import "testing"

func TestMakers(t *testing.T) {
	want := map[string]string{
		"bc:24:11:4a:9f:02": "Proxmox",
		"b8:27:eb:00:00:01": "Raspberry Pi", // Foundation
		"dc:a6:32:00:00:01": "Raspberry Pi", // Trading Ltd
		"00:1b:21:00:00:01": "Intel",
		"00:e0:4c:00:00:01": "Realtek",
		"00:14:22:00:00:01": "Dell",
		"3c:d9:2b:00:00:01": "HP",
		"3c:ec:ef:00:00:01": "Supermicro",
		"00:0c:29:00:00:01": "VMware",
		"00:15:5d:00:00:01": "Microsoft",
		"04:d4:c4:00:00:01": "ASUS",
		"18:c0:4d:00:00:01": "Gigabyte",
		"d8:bb:c1:00:00:01": "MSI",
		"6c:4b:90:00:00:01": "LiteON",
		"52:54:00:12:34:56": "QEMU",
		"8c:1f:64:af:a1:23": "DATA ELECTRONIC DEVICES",       // a block of 36 bits
		"8c:1f:64:ff:f0:00": "",                              // the IEEE itself, split into those
		"c8:5c:e2:7f:ff:ff": "SYNERGY SYSTEMS AND SOLUTIONS", // 28 bits
		"74:1a:e0:9f:ff:ff": "",                              // "Private"
		"02:fa:ce:00:00:01": "",                              // locally administered
		"be:24:11:4a:9f:02": "",
		"":                  "",
	}
	var macs []string
	for mac := range want {
		macs = append(macs, mac)
	}
	got := Makers(macs)
	for mac, name := range want {
		if got[mac] != name {
			t.Errorf("%s: %q, want %q", mac, got[mac], name)
		}
	}
}

func BenchmarkMakers(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		Makers([]string{"bc:24:11:4a:9f:02"})
	}
}
