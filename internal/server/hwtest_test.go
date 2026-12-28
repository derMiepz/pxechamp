package server

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// hwtest runs entries/hwtest/autorun as the command it installs, with a made-up /sys (files),
// and stand-ins for the programs: dmesg prints the kernel log, stressapptest is a script, and
// smartctl prints smart/DISK from files. ../bin/NAME in files is one more program, ../minutes the time.
func hwtest(t *testing.T, files map[string]string, kernel, stressapptest string) string {
	t.Helper()
	root, bin := t.TempDir(), t.TempDir()
	write := func(path, text string) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range files {
		write(filepath.Join(root, "sys", name), text)
	}
	write(filepath.Join(root, "kernel"), kernel)
	write(bin+"/dmesg", "#!/bin/sh\n[ $1 = -W ] || exit 0\nsleep 0.5; cat $HWTEST_ROOT/kernel; exec sleep 30\n")
	write(bin+"/smartctl", "#!/bin/bash\nfor disk; do :; done; cat $HWTEST_ROOT/sys/smart/${disk##*/}\n")
	write(bin+"/stressapptest", "#!/bin/bash\n"+stressapptest)
	// one that hangs fails here, with what it has printed, and takes its programs along
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "entries/hwtest/autorun", cmp.Or(files["../minutes"], "1"))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 10 * time.Second // for a program that is left over and keeps the output open
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Env = append(os.Environ(), "HWTEST_ROOT="+root, "HWTEST_HARDWARE=entries/quick-install/hardware", "PATH="+bin+":"+root+"/bin:"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	_, end, _ := strings.Cut(string(out), "\x1b[H\x1b[2J") // what stays on the screen
	return end
}

func TestHardwareTest(t *testing.T) {
	t.Parallel()
	const (
		pass = "sleep 2; echo 'Status: PASS - please verify no corrected errors'\n"
		edac = "devices/system/edac/mc/mc0/"
		aer  = "bus/pci/devices/0000:00:1c.0/"
		heat = "devices/system/cpu/cpu1/thermal_throttle/core_throttle_count"
	)
	// the counters start at what happened before the test
	sys := map[string]string{
		"class/hwmon/hwmon0/name": "nvme\n", "class/hwmon/hwmon0/temp1_input": "99000\n",
		"class/hwmon/hwmon1/name": "k10temp\n", "class/hwmon/hwmon1/temp1_input": "95000\n", "class/hwmon/hwmon1/temp1_label": "Tctl\n",
		"class/hwmon/hwmon1/temp2_input": "71500\n", "class/hwmon/hwmon1/temp2_label": "Tdie\n",
		edac + "ce_count": "7\n", edac + "ue_count": "1\n", heat: "5\n",
		aer + "aer_dev_correctable": "RxErr 2\nTOTAL_ERR_COR 2\n", aer + "aer_dev_fatal": "DLP 0\nTOTAL_ERR_FATAL 0\n", aer + "aer_dev_nonfatal": "DLP 0\nTOTAL_ERR_NONFATAL 0\n",
	}
	set := func(name, text string) string {
		return "sleep 1; printf '" + text + "' >$HWTEST_ROOT/sys/" + name + "\n" + pass
	}
	const failed, passed, warned = "\x1b[1;97;41m", "\x1b[1;97;42m", "with warnings"
	for _, c := range []struct {
		name, kernel, program string
		want                  []string
	}{
		{"pass", "", pass, []string{passed, "71 °C now, 71 °C highest", "Slowed by heat       no", "Memory errors (ECC)  none", "PCIe errors          none"}},
		{"wrong data", "", "echo 'Report Error: miscompare : DIMM Unknown : 1 : 3s'; echo 'Status: FAIL - test discovered HW problems'; exit 1", []string{failed, "The test found 1 errors"}},
		{"ECC corrected", "", set(edac+"ce_count", "9\\n"), []string{warned, "2 corrected, 0 uncorrected", "ECC corrected memory errors"}},
		{"ECC uncorrected", "", set(edac+"ue_count", "2\\n"), []string{failed, "0 corrected, 1 uncorrected"}},
		{"PCIe corrected", "", set(aer+"aer_dev_correctable", "RxErr 3\\nTOTAL_ERR_COR 3\\n"), []string{warned, "1 corrected, 0 uncorrected", "PCIe corrected"}},
		{"PCIe fatal", "", set(aer+"aer_dev_fatal", "DLP 1\\nTOTAL_ERR_FATAL 1\\n"), []string{failed, "A PCIe device had"}},
		{"heat", "", set(heat, "6\\n"), []string{warned, "Slowed by heat       \x1b[1;93myes", "too hot"}},
		{"machine check, Intel corrected", "mce: [Hardware Error]: Machine check events logged\nmce: [Hardware Error]: CPU 0: Machine Check: 0 Bank 7: 9c00004000010092\n", pass,
			[]string{warned, "Machine checks       \x1b[1;93m1 corrected, 0 uncorrected", "Bank 7: 9c00004000010092"}},
		{"machine check, uncorrected", "mce: [Hardware Error]: CPU 2: Machine Check Exception: 5 Bank 4: b200000000070f0f\n", pass, []string{failed, "0 corrected, 1 uncorrected"}},
		{"machine check, AMD", "[Hardware Error]: Corrected error, no action required.\n[Hardware Error]: Deferred error, no action required.\n", pass, []string{failed, "1 corrected, 1 uncorrected"}},
		{"firmware", "{1}[Hardware Error]: event severity: corrected\n{1}[Hardware Error]:  Error 0, type: corrected\n", pass, []string{warned, "1 corrected, 0 uncorrected"}},
		{"only counted", "mce: [Hardware Error]: Machine check events logged\n", pass, []string{warned, "1 corrected, 0 uncorrected"}},
		{"stopped", "", "trap '' TERM\n(sleep 1; kill -INT $PPID; sleep 0.1; kill -INT $PPID) &\nwhile :; do sleep 0.1; done", []string{"STOPPED: no result"}},
		{"stopped after an error", "", "echo 'Report Error: miscompare : DIMM Unknown : 1 : 3s'\n(sleep 1; kill -INT $PPID) &\nwhile :; do sleep 0.1; done", []string{failed, "The test found 1 errors"}},
		{"did not run", "", "echo 'Status: FAIL - test encountered procedural errors'; exit 1", []string{"NO RESULT", "procedural errors"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := hwtest(t, sys, c.kernel, c.program)
			for _, want := range c.want {
				if !strings.Contains(out, want) {
					t.Errorf("no %q in\n%s", want, out)
				}
			}
			if strings.Contains(out, passed) != (c.name == "pass") {
				t.Errorf("a plain PASS only without any error:\n%s", out)
			}
		})
	}
	t.Run("nothing reported", func(t *testing.T) {
		out := hwtest(t, nil, "", pass)
		if n := strings.Count(out, "not reported"); n != 4 || !strings.Contains(out, passed) {
			t.Errorf("%d times not reported, want 4 and a PASS:\n%s", n, out)
		}
	})
}

// What smartctl 7.5 prints with -j -iHA -l ssd, shortened, with made-up values.
const (
	nvmeGood = `{"device":{"name":"/dev/nvme0n1","type":"nvme","protocol":"NVMe"},"model_name":"Samsung SSD 980 1TB","smart_support":{"available":true,"enabled":true},
		"smart_status":{"passed":true,"nvme":{"value":0}},"nvme_smart_health_information_log":{"critical_warning":0,"temperature":41,"available_spare":100,
		"available_spare_threshold":10,"percentage_used":3,"media_errors":0,"num_err_log_entries":812},"temperature":{"current":41},"spare_available":{"current_percent":100,"threshold_percent":10},
		"endurance_used":{"current_percent":3},"power_on_time":{"hours":8120}}`
	hddBad = `{"device":{"name":"/dev/sda","type":"sat","protocol":"ATA"},"model_name":"WDC WD40EFRX-68N32N0","rotation_rate":5400,"smart_support":{"available":true,"enabled":true},
		"smart_status":{"passed":true},"ata_smart_attributes":{"revision":16,"table":[
		{"id":5,"name":"Reallocated_Sector_Ct","value":199,"worst":199,"thresh":140,"when_failed":"","raw":{"value":524296,"string":"8 (8 0)"}},
		{"id":9,"name":"Power_On_Hours","value":58,"worst":58,"thresh":0,"when_failed":"","raw":{"value":31044,"string":"31044"}},
		{"id":197,"name":"Current_Pending_Sector","value":200,"worst":200,"thresh":0,"when_failed":"","raw":{"value":4,"string":"4"}},
		{"id":198,"name":"Offline_Uncorrectable","value":100,"worst":253,"thresh":0,"when_failed":"","raw":{"value":3,"string":"3"}}]},
		"temperature":{"current":36},"power_on_time":{"hours":31044}}`
	// 197 of this maker is no count of sectors
	ssdGood = `{"device":{"name":"/dev/sdb","type":"sat","protocol":"ATA"},"model_name":"CT500MX500SSD1","rotation_rate":0,"smart_support":{"available":true,"enabled":true},
		"smart_status":{"passed":true},"ata_smart_attributes":{"revision":16,"table":[
		{"id":5,"name":"Reallocate_NAND_Blk_Cnt","value":100,"worst":100,"thresh":10,"when_failed":"","raw":{"value":2,"string":"2"}},
		{"id":197,"name":"Current_Pending_ECC_Cnt","value":100,"worst":100,"thresh":0,"when_failed":"","raw":{"value":1,"string":"1"}}]},
		"temperature":{"current":29},"endurance_used":{"current_percent":12},"power_on_time":{"hours":15210}}`
	noSmart = `{"device":{"name":"/dev/sdc","type":"scsi","protocol":"SCSI"},"model_name":"QEMU QEMU HARDDISK","smart_support":{"available":false},"temperature":{"current":0}}`
)

func TestHardwareTestDisks(t *testing.T) {
	t.Parallel()
	const (
		pass                   = "sleep 1; echo 'Status: PASS - please verify no corrected errors'\n"
		failed, passed, warned = "\x1b[1;97;41m", "\x1b[1;97;42m", "with warnings"
		ok, warn, fail         = "OK   ", "\x1b[1;93mWARN\x1b[0m ", "\x1b[1;91mFAIL\x1b[0m "
	)
	with := func(sample string, oldnew ...string) string {
		out := strings.NewReplacer(oldnew...).Replace(sample)
		if out == sample && oldnew != nil {
			t.Fatalf("%q is not in the sample", oldnew[0])
		}
		return out
	}
	nvme := " nvme0n1  Samsung SSD 980 1 "
	many := map[string]string{"sdc": noSmart, "sdz": hddBad}
	for _, d := range "defghijklmn" {
		many["sd"+string(d)] = ssdGood
	}
	for _, c := range []struct {
		name   string
		disks  map[string]string
		kernel string
		want   []string
	}{
		{"healthy NVMe", map[string]string{"nvme0n1": nvmeGood}, "", []string{passed, nvme + ok + "41 °C  3 % used        8120 h"}},
		{"bad hard disk", map[string]string{"sda": hddBad}, "", []string{warned, " sda      WDC WD40EFRX-68N3 " + warn + "36 °C  12 bad sectors  31044 h", "bad sectors, so back it up: sda."}},
		{"healthy hard disk", map[string]string{"sda": with(hddBad, "8 (8 0)", "0 (8 0)", `"4"`, `"0"`, `"3"`, `"0"`)}, "", []string{passed, ok + "36 °C  0 bad sectors   31044 h"}},
		{"bogus count", map[string]string{"sda": with(hddBad, "8 (8 0)", "1", `"4"`, `"281474976710655"`, `"3"`, `"0"`)}, "", []string{warned, "1 bad sector "}},
		{"SATA SSD", map[string]string{"sdb": ssdGood}, "", []string{passed, " sdb      CT500MX500SSD1    " + ok + "29 °C  12 % used       15210 h"}},
		{"no SMART", map[string]string{"sdc": noSmart, "vda": ""}, "", []string{passed, " sdc      QEMU QEMU HARDDIS not reported", " vda      made by sysfs     not reported"}},
		{"failing hard disk", map[string]string{"sda": with(hddBad, `"passed":true`, `"passed":false`)}, "", []string{failed, fail, "The disk itself says that it is failing: sda.", "bad sectors"}},
		{"failing NVMe", map[string]string{"nvme0n1": with(nvmeGood, `"critical_warning":0`, `"critical_warning":4`)}, "", []string{failed, nvme + fail, "failing: nvme0n1."}},
		{"hot NVMe", map[string]string{"nvme0n1": with(nvmeGood, `"passed":true`, `"passed":false`, `"critical_warning":0`, `"critical_warning":2`)}, "", []string{warned, warn, "outside its temperature range: nvme0n1."}},
		{"worn NVMe", map[string]string{"nvme0n1": with(nvmeGood, `"available_spare":100`, `"available_spare":9`, `"media_errors":0`, `"media_errors":2`, `"current_percent":3`, `"current_percent":104`)}, "",
			[]string{warned, "2 media errors", "could not read some of its data: nvme0n1.", "too few spare blocks left: nvme0n1.", "used up the writes it is made for: nvme0n1."}},
		{"failing SAS disk", map[string]string{"sdc": `{"model_name":"SEAGATE ST4000NM","smart_support":{"available":true,"enabled":false},"smart_status":{"passed":false,"scsi":{"asc":93,"ascq":16}},"scsi_grown_defect_list":7}`}, "",
			[]string{failed, " sdc      SEAGATE ST4000NM  " + fail + "       7 bad sectors"}},
		{"warm SAS disk", map[string]string{"sdc": `{"model_name":"SEAGATE ST4000NM","smart_support":{"available":true,"enabled":true},"smart_status":{"passed":false,"scsi":{"asc":11,"ascq":1}},"scsi_grown_defect_list":0}`}, "",
			[]string{warned, warn, "gives a warning: sdc."}},
		{"kernel errors", map[string]string{"sdb": ssdGood}, "I/O error, dev sr0, sector 0 op 0x0:(READ)\nI/O error, dev sdb, sector 2048 op 0x0:(READ) flags 0x0\nnvme nvme0: I/O tag 1 (1001) QID 1 timeout, aborting\n",
			[]string{warned, "The kernel reported 2 errors of disks", "I/O error, dev sdb, sector 2048", ok}},
		{"many", many, "", []string{warned, " sdz      WDC", " sdd      CT500", " and 11 more, no problem reported"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			// neither a partition nor a loop device, an optical drive, an empty card reader
			sys := map[string]string{"class/block/loop0/size": "8\n", "class/block/sr0/size": "8\n", "class/block/sda1/size": "8\n", "class/block/sdy/size": "0\n"}
			for name, sample := range c.disks {
				sys["class/block/"+name+"/size"], sys["class/block/"+name+"/device/model"] = "8\n", "made by sysfs   \n"
				sys["smart/"+name] = sample
			}
			out := hwtest(t, sys, c.kernel, pass)
			for _, want := range c.want {
				if !strings.Contains(out, want) {
					t.Errorf("no %q in\n%s", want, out)
				}
			}
			if n := strings.Count(out, "\n"); n > 23 && c.name != "worn NVMe" {
				t.Errorf("%d lines and the prompt, for a screen of 24:\n%s", n, out)
			}
			for _, no := range []string{"loop0", " sr0  ", "sda1", "sdy"} {
				if strings.Contains(out, no) {
					t.Errorf("%s is no disk:\n%s", no, out)
				}
			}
		})
	}
}

// The entry boots the files of SystemRescue and its own.
func TestUses(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	setEnabled(ts.app.db, "hwtest", true)
	if m := ts.menu(t); strings.Contains(m, "hwtest") {
		t.Errorf("in the menu without SystemRescue:\n%s", m)
	}
	install(t, ts.app.about.Data, "systemrescue", "13.04")
	os.WriteFile(filepath.Join(ts.app.about.Data, "entries/systemrescue/13.04/kernel"), []byte("K"), 0o644)
	m := ts.menu(t)
	for _, want := range []string{"item hwtest Hardware test ${} >\n", "/files/hwtest/sysresccd/boot/x86_64/vmlinuz ", "/files/hwtest/memcheck /hooks/memdisk mode=755 ||", "/files/hwtest ar_attempts=5 hwtest.mac=${netX/mac} ${watchargs} hwtest.minutes=20 ||"} {
		if !strings.Contains(m, want) {
			t.Errorf("menu lacks %q:\n%s", want, m)
		}
	}
	ts.want(t, c, "GET", "/files/hwtest/kernel", "", 200, "K")
	ts.want(t, c, "GET", "/files/hwtest/autorun", "", 200, "stressapptest")
	ts.want(t, c, "GET", "/files/systemrescue/autorun", "", 404, "")
}
