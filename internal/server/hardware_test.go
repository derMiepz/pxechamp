package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHardwareReport(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	send := func(body string, status int) {
		t.Helper()
		ts.want(t, http.DefaultClient, "POST", "/client/hardware", body, status, "")
	}
	report := "mac " + mac1 + "\ntpm 2\ncpu Ryzen\nslot A1: empty\nslot A2: 16 GB\nboard  ,\nother x\n"
	send(report, 404) // a machine that is not in the list
	ts.next(t, mac1, "efi")
	ts.want(t, c, "GET", "/api/v1/machines/"+mac1, "", 200, `"hardware":null`)
	send(report, 204)
	ts.want(t, c, "GET", "/api/v1/machines/"+mac1, "", 200, `"rows":[{"label":"CPU","value":"Ryzen"},{"label":"RAM slots","value":"A1: empty"},{"label":"RAM slots","value":"A2: 16 GB"},{"label":"TPM","value":"2"}]`)
	cs := ts.app.clients
	cs.save()
	send(report, 204)
	if len(cs.dirty) > 0 {
		t.Error("a report without news is written to the disk")
	}
	if again, err := newClients(ts.app.db, newEvents()); err != nil || len(again.byMAC[mac1].Hardware.Rows) != 4 {
		t.Errorf("after a restart: %v", err)
	}
	for _, bad := range []string{"", "mac " + mac1, "cpu x", "mac x\ncpu x", strings.Repeat("x", 40<<10)} {
		send(bad, 400)
	}
	_, h, _ := readHardware("mac " + mac1 + "\ncpu a\x1b[31m\ncpu b\n" + strings.Repeat("disk "+strings.Repeat("é", 400)+"\n", 40))
	if len(h.Rows) != 33 || h.Rows[0].Value != "a[31m" || len([]rune(h.Rows[1].Value)) != 120 {
		t.Errorf("made-up values: %d %+v", len(h.Rows), h.Rows[:2])
	}
}

// What the script reads from a machine: the hardware test sends it beside the test.
func TestHardwareInfo(t *testing.T) {
	sent := make(chan *hardware, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if mac, h, _ := readHardware(string(b)); r.URL.Path == "/client/hardware" && mac == mac1 {
			sent <- h
		}
	}))
	defer s.Close()
	print := func(text string) string { return "#!/bin/sh\ncat <<'END'\n" + text + "\nEND\n" }
	files := map[string]string{
		"../proc/cmdline":  "ar_source=" + s.URL + "/files/hwtest hwtest.mac=" + mac1 + " hwtest.minutes=1\n",
		"../bin/lscpu":     print("CPU(s):                 12\nModel name:            AMD Ryzen 5 3600 6-Core Processor\n  Core(s) per socket:  6\n  Socket(s):           1"),
		"../bin/lspci":     print("00:1f.6 Ethernet controller: Intel Corporation Ethernet Connection I219-LM (rev 21)\n01:00.0 VGA compatible controller: NVIDIA Corporation TU116 [GeForce GTX 1660] (rev a1)\n02:00.0 Network controller: Intel Corporation Wi-Fi 6 AX200 (rev 1a)"),
		"../bin/dmidecode": print("Handle 0x1\nMemory Device\n\tSize: 16 GB\n\tLocator: DIMM_A2\n\tType: DDR4\n\tSpeed: 3200 MT/s\n\tManufacturer: Kingston\n\tPart Number: KHX3200\n\nHandle 0x2\nMemory Device\n\tSize: No Module Installed\n\tLocator: DIMM_B2\n\tType: Unknown\n\nHandle 0x3\nMemory Device\n\tSize: 512 MiB\n\tLocator: DIMM_C2\n\tType: DDR4"),

		"class/dmi/id/board_vendor": "ASRock\n", "class/dmi/id/board_name": "B450M Pro4\n", "class/dmi/id/bios_version": "P3.90\n", "class/dmi/id/bios_date": "12/09/2024\n",
		"class/block/nvme0n1/size": "1953525168\n", "class/block/nvme0n1/device/model": "Samsung SSD 980 1TB   \n", "class/block/nvme0n1/queue/rotational": "0\n",
		"class/block/nvme0n1/eui": "00 25 38 b9 11 5b 01 aa\n", "class/block/nvme0n1/nguid": "00000000-0000-0000-0000-000000000000\n",
		"class/block/sda/size": "976773168\n", "class/block/sda/device/model": "Default string\n", "class/block/sda/queue/rotational": "1\n",
		"class/net/lo/address": "00:00:00:00:00:00\n", "class/net/eno1/address": mac1 + "\n", "class/net/eno1/device/x": "", "bus/pci/devices/0000:00:1f.6/driver": "",
		"class/tpm/tpm0/tpm_version_major": "2\n", "firmware/efi/efivars/SecureBoot-8be4df61-93ca-11d2-aa0d-00e098032b8c": "\x06\x00\x00\x00\x01",
	}
	hwtest(t, files, "", "sleep 1; echo 'Status: PASS - please verify no corrected errors'\n")
	var got *hardware
	select {
	case got = <-sent:
	case <-time.After(20 * time.Second):
	}
	want := []hardwareRow{{"CPU", "AMD Ryzen 5 3600 6-Core Processor, 6 cores, 12 threads"}, {"RAM", "16.5 GB, 2 of 3 slots used"},
		{"RAM slots", "DIMM_A2: 16 GB DDR4 3200 MT/s, Kingston KHX3200"}, {"RAM slots", "DIMM_B2: empty"}, {"RAM slots", "DIMM_C2: 512 MB DDR4"},
		{"Disks", "nvme0n1: 1.0 TB Samsung SSD 980 1TB"}, {"Disks", "sda: 500 GB, hard disk"},
		{"Graphics", "NVIDIA Corporation TU116 [GeForce GTX 1660]"}, {"Network", "eno1: " + mac1}, {"Network", "Intel Corporation Wi-Fi 6 AX200"},
		{"Mainboard", "ASRock B450M Pro4"}, {"BIOS", "P3.90, 2024-12-09"}, {"Secure Boot", "on"}, {"TPM", "2.0"}}
	if got == nil || !slices.Equal(got.Rows, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}

	// the same in the shell of Quick install
	root, busybox := t.TempDir(), t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, "sys", name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if exec.Command("busybox", "--install", "-s", busybox).Run() != nil {
		t.Skip("no busybox")
	}
	cmd := exec.Command("busybox", "sh", "-c", ". entries/quick-install/hardware; hardware")
	cmd.Env = []string{"sys=" + root + "/sys", "PATH=" + root + "/bin:" + busybox}
	b, err := cmd.CombinedOutput()
	if _, h, _ := readHardware("mac " + mac1 + "\n" + string(b)); err != nil || h == nil || !slices.Equal(h.Rows, want) {
		t.Errorf("busybox: %v\n%s", err, b)
	}
	if d := readDiskIDs(string(b)); len(d) != 2 || !slices.Equal(d[0].IDs, []string{"002538B9115B01AA"}) || d[1].IDs != nil {
		t.Errorf("the numbers of the disks: %+v", d)
	}
}

// A report keeps what it cannot tell, and takes away what is gone.
func TestHardwareReportsTogether(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	ts.next(t, mac1, "efi")
	send := func(body, rows string) {
		t.Helper()
		ts.want(t, http.DefaultClient, "POST", "/client/hardware", "mac "+mac1+"\n"+body, 204, "")
		ts.want(t, c, "GET", "/api/v1/machines/"+mac1, "", 200, `"rows":[`+rows+`]`)
	}
	send("cpu A\nram 8 GB\nslot 1: 8 GB\ndisk sda: 1 TB\ndisk sdb: 2 TB\ngraphics G\ntpm 2.0",
		`{"label":"CPU","value":"A"},{"label":"RAM","value":"8 GB"},{"label":"RAM slots","value":"1: 8 GB"},{"label":"Disks","value":"sda: 1 TB"},{"label":"Disks","value":"sdb: 2 TB"},{"label":"Graphics","value":"G"},{"label":"TPM","value":"2.0"}`)
	send("cpu B\ndisk sda: 4 TB\ngraphics", // no RAM: no tool for it. One disk less, no graphics card any more
		`{"label":"CPU","value":"B"},{"label":"RAM","value":"8 GB"},{"label":"RAM slots","value":"1: 8 GB"},{"label":"Disks","value":"sda: 4 TB"},{"label":"TPM","value":"2.0"}`)
	ts.want(t, http.DefaultClient, "POST", "/client/hardware", "mac "+mac1+"\n", 400, "")
	ts.want(t, c, "GET", "/api/v1/machines/"+mac1+"/log", "", 200, "The hardware could not be read")
}
