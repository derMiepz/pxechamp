//go:build e2e

package e2e

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestZeroTouchWindows installs Windows 11 Pro on the NVMe disk of a PC that has a SATA disk with data, too. The Hardware
// scan, a Linux, tells the disks, so this shows how Windows calls the same ones. Nobody presses a key at the machine.
// eui64: the NVMe disk has an identifier, as most real ones, which Windows tells instead of the serial number. This one
// ends when Windows writes to the disk.
// key: somebody presses a key 3 seconds before it erases the disk. This one ends then.
// server: Windows Server 2025 on a VirtIO disk, as Proxmox makes them, but with serial numbers.
func TestZeroTouchWindows(t *testing.T) {
	t.Run("serial", func(t *testing.T) { zeroTouchWindows(t, win11, "Windows 11 Pro", "champ", "", false) })
	t.Run("eui64", func(t *testing.T) { zeroTouchWindows(t, win11, "Windows 11 Pro", "champ", "0x0025385b01b41c2d", false) })
	t.Run("key", func(t *testing.T) { zeroTouchWindows(t, win11, "Windows 11 Pro", "champ", "", true) })
	t.Run("server", func(t *testing.T) {
		zeroTouchWindows(t, server2025, "Windows Server 2025 Standard[^\"]*Desktop Experience[^\"]*", "Administrator", "", false)
	})
}

func zeroTouchWindows(t *testing.T, windows, label, user, eui64 string, key3 bool) {
	n, logs, api, id := zeroTouchNet(t, windows)
	data, sum := n.dataDisk(t)
	before := sum()
	hw := append([]string{"-cpu", "host", "-smp", "4"}, n.pc11(t, false)...)
	if eui64 != "" {
		hw = append(hw[:len(hw)-1], "nvme,serial=pxechamp,id=nvme", "-device", "nvme-ns,drive=d0,bus=nvme,bootindex=2,eui64="+eui64)
	}
	other := "ide-hd,drive=data,bus=ide.0,serial=E2EKEEP1"
	if windows == server2025 {
		hw = n.virtio(t, hw, "virtio-scsi-pci,id=scsi -device scsi-hd,drive=d0,bus=scsi.0,scsi-id=1,serial=pxechamp,bootindex=2")
		other = "scsi-hd,drive=data,bus=scsi.0,scsi-id=0,serial=E2EKEEP1"
	}
	hw = append(hw, "-drive", "if=none,id=data,format=raw,file="+data, "-device", other)
	vm, ip := n.clientHW(t, true, 4096, cmp.Or(n.windowsNIC, "e1000e"), hw...)
	mac, menu := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load()), fetched(ip, "/client/next", "200")
	defer func() {
		if t.Failed() {
			t.Logf("screen: %s\n%s", n.screendump(t, vm, vm+"-failed"), api(t, "GET", "/v1/machines", ""))
		}
	}()
	logs.wait(t, "menu", 180*time.Second, menu)
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"hwinfo"}`)
	n.monitor(t, vm, "system_reset")
	plans, key := "", []string(nil)
	for deadline := time.Now().Add(3 * time.Minute); key == nil; time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			t.Fatal("no disks from the scan")
		}
		plans = api(t, "GET", "/install/plans", "")
		key = regexp.MustCompile(`"key":("[^"]*\|pxechamp")`).FindStringSubmatch(plans)
	}
	t.Logf("Linux: %s", regexp.MustCompile(`"machines":.*`).FindString(plans))
	if eui64 != "" { // Linux trusts no identifier of a disk of QEMU (NVME_QUIRK_BOGUS_NID), so this says what it tells of a real one
		body := "mac " + mac + "\ncpu x\ndiskid nvme0n1|68719476736|QEMU NVMe Ctrl nvme|pxechamp|" + strings.TrimPrefix(eui64, "0x") +
			"\ndiskhas nothing that Linux knows\ndiskid sda|2147483648|QEMU HARDDISK sata|E2EKEEP1|\n"
		if out, err := exec.Command("sudo", "ip", "netns", "exec", ns+"-server", "curl", "-sS", "--fail-with-body", "--data-binary", body, "http://10.99.0.2:7930/client/hardware").CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	system := regexp.MustCompile(`"next":"` + id + `/unattended","image":("[^"]*"),"label":"` + label + ` \(Unattended\)"`).FindStringSubmatch(plans)
	if system == nil {
		t.Fatalf("no %s: %.600s", label, plans)
	}
	api(t, "POST", "/install/plans", `{"confirm":true,"next":"`+id+`/unattended","image":`+system[1]+`,"user":"`+user+`","timezone":"Europe/Vienna","keymap":"de","machines":[{"mac":"`+mac+`","hostname":"winzero","disk":`+key[1]+`}]}`)
	if key3 {
		// what is on the empty disk. Windows gives a disk without a signature one as soon as it starts: 4 bytes at 440
		disk := func() string {
			out, err := exec.Command("sudo", "sh", "-c", `du -k "$1" | cut -f 1; cmp -l "$1" /dev/zero 2>/dev/null | head -n 20 | awk '$1 < 441 || $1 > 444'`, "sh", n.path("pc11.img")).CombinedOutput()
			if err != nil {
				t.Fatalf("%v %s", err, out)
			}
			return strings.TrimSpace(string(out))
		}
		if s := disk(); s != "0" {
			t.Fatalf("the disk is not empty: %s", s)
		}
		n.monitor(t, vm, "system_reset")
		n.installState(t, vm, mac, "auto", 15*time.Minute)
		n.keyAtThree(t, vm, mac)
		n.installState(t, vm, mac, "waiting", 10*time.Second)
		time.Sleep(35 * time.Second) // more than the countdown
		t.Log(n.screendump(t, vm, vm+"-cancelled"))
		if s := api(t, "GET", "/install/"+mac, ""); !strings.Contains(s, `"state":"waiting"`) {
			t.Errorf("it goes on: %s", s)
		}
		if s := api(t, "GET", "/v1/machines", ""); !strings.Contains(s, `"stopped":"somebody pressed a key at the machine"`) {
			t.Errorf("its page does not say why: %s", s)
		}
		if sum() != before {
			t.Error("the disk with data has changed")
		}
		if s := disk(); s != "0" && s != "4" {
			t.Errorf("something was written to the disk: %s", s)
		}
		return
	}
	start := time.Now()
	n.monitor(t, vm, "system_reset")
	offer := n.installState(t, vm, mac, "auto", 15*time.Minute)
	disks := regexp.MustCompile(`"disks":.*?\],"keymaps"`).FindString(offer)
	t.Logf("Windows: %s", disks)
	if eui64 != "" && !regexp.MustCompile(`"serial":"0025_385B_01B4_1C2D\.?"`).MatchString(disks) {
		t.Error("not the identifier, so this tests nothing")
	}
	state := regexp.MustCompile(`"state":"(\w+)","percent":\d+,"text":"[^"]*"`)
	for shots := 1; ; shots++ {
		s := state.FindStringSubmatch(api(t, "GET", "/install/"+mac, ""))
		t.Logf("%s %v", time.Since(start).Round(time.Second), s)
		if s != nil && s[1] == "done" {
			break
		}
		if percent := regexp.MustCompile(`"state":"writing","percent":([5-9]|\d\d)`); eui64 != "" && s != nil && percent.MatchString(s[0]) {
			if sum() != before {
				t.Error("the disk with data has changed")
			}
			return
		}
		if s == nil || s[1] == "waiting" || s[1] == "failed" || time.Since(start) > 100*time.Minute {
			t.Fatal("it does not install itself")
		}
		time.Sleep(20 * time.Second)
		n.screendump(t, vm, fmt.Sprintf("%s-%02d", vm, min(shots, 12)))
	}
	t.Logf("installed after %s", time.Since(start).Round(time.Second))
	time.Sleep(3 * time.Minute) // the first sign-in goes on
	t.Log(n.screendump(t, vm, vm+"-desktop"))
	if s := api(t, "GET", "/install/"+mac, ""); !regexp.MustCompile(`"user":"` + user + `","password":"` + randomPassword + `"`).MatchString(s) {
		t.Errorf("no password on the page: %s", s)
	}
	if sum() != before {
		t.Error("the disk with data has changed")
	}
	menus := logs.count(menu)
	n.monitor(t, vm, "system_reset")
	logs.waitN(t, "the menu", menus+1, 180*time.Second, menu)
	time.Sleep(30 * time.Second)
	if s := api(t, "GET", "/v1/machines", ""); strings.Contains(s, `"plan"`) || !strings.Contains(s, `"state":"done"`) || strings.Contains(s, `"stopped"`) {
		t.Errorf("after a restart: %s", s)
	}
}

// zeroTouchNet starts pxechamp with a Windows, Quick install and the Hardware scan.
func zeroTouchNet(t *testing.T, windows string) (n *testnet, logs *logLines, api func(t *testing.T, method, path, body string) string, id string) {
	if _, err := os.Stat(filepath.Join(winDir, windows)); err != nil {
		t.Skip(err)
	}
	n = newTestnet(t)
	var version string
	id, version, _ = strings.Cut(windows, "/")
	dir := n.path("data/entries/" + id)
	os.MkdirAll(dir, 0o755)
	os.Symlink(filepath.Join(winDir, windows), filepath.Join(dir, version))
	os.Symlink(version, dir+"/current")
	logs, api = n.quickInstall(t)
	logs.wait(t, "the share", 10*time.Second, func(l string) bool { return strings.Contains(l, "listen=10.99.0.2:445") })
	api(t, "PUT", "/entries/hwinfo", `{"enabled":true}`)
	api(t, "PUT", "/settings", `{"update_time":"04:00","menu_timeout":5,"zero_touch":true}`)
	return n, logs, api, id
}

// dataDisk makes a disk with a file system, and returns its file and what tells its checksum.
func (n *testnet) dataDisk(t *testing.T) (file string, sum func() string) {
	file = n.path("data.disk")
	if out, err := exec.Command("sh", "-c", `set -e; mkdir "$1.d"; head -c 20M /dev/urandom >"$1.d/photos"; truncate -s 2G "$1"
		echo 'start=2048, type=linux, name=photos' | /usr/sbin/sfdisk -q -X gpt "$1"; /usr/sbin/mkfs.ext4 -q -L photos -d "$1.d" -E offset=1048576 "$1" 2000M`, "sh", file).CombinedOutput(); err != nil {
		t.Fatalf("the disk with data: %v %s", err, out)
	}
	return file, func() string {
		out, err := exec.Command("sudo", "sha256sum", file).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
}

// ownAnswers erases Disk 1 of a PC with BIOS, and asks nothing up to the desktop.
const ownAnswers = `<?xml version="1.0" encoding="utf-8"?>
<unattend xmlns="urn:schemas-microsoft-com:unattend" xmlns:wcm="http://schemas.microsoft.com/WMIConfig/2002/State">
	<settings pass="windowsPE">
		<component name="Microsoft-Windows-International-Core-WinPE" ATTRIBUTES>
			<SetupUILanguage><UILanguage>en-US</UILanguage></SetupUILanguage>
			<InputLocale>0409:00000409</InputLocale><SystemLocale>en-US</SystemLocale><UILanguage>en-US</UILanguage><UserLocale>en-US</UserLocale>
		</component>
		<component name="Microsoft-Windows-Setup" ATTRIBUTES>
			<DiskConfiguration><Disk wcm:action="add">
				<DiskID>1</DiskID><WillWipeDisk>true</WillWipeDisk>
				<CreatePartitions><CreatePartition wcm:action="add"><Order>1</Order><Type>Primary</Type><Extend>true</Extend></CreatePartition></CreatePartitions>
				<ModifyPartitions><ModifyPartition wcm:action="add"><Order>1</Order><PartitionID>1</PartitionID><Format>NTFS</Format><Active>true</Active><Letter>C</Letter></ModifyPartition></ModifyPartitions>
			</Disk></DiskConfiguration>
			<ImageInstall><OSImage>
				<InstallFrom><MetaData wcm:action="add"><Key>/IMAGE/NAME</Key><Value>Windows 10 Pro</Value></MetaData></InstallFrom>
				<InstallTo><DiskID>1</DiskID><PartitionID>1</PartitionID></InstallTo>
			</OSImage></ImageInstall>
			<UserData><AcceptEula>true</AcceptEula><ProductKey><Key></Key><WillShowUI>Never</WillShowUI></ProductKey></UserData>
		</component>
	</settings>
	<settings pass="oobeSystem">
		<component name="Microsoft-Windows-International-Core" ATTRIBUTES>
			<InputLocale>0409:00000409</InputLocale><SystemLocale>en-US</SystemLocale><UILanguage>en-US</UILanguage><UserLocale>en-US</UserLocale>
		</component>
		<component name="Microsoft-Windows-Shell-Setup" ATTRIBUTES>
			<OOBE><HideEULAPage>true</HideEULAPage><HideOnlineAccountScreens>true</HideOnlineAccountScreens><HideWirelessSetupInOOBE>true</HideWirelessSetupInOOBE><ProtectYourPC>3</ProtectYourPC></OOBE>
			<UserAccounts><LocalAccounts><LocalAccount wcm:action="add"><Name>mine</Name><Group>Administrators</Group><Password><Value>e2e-only</Value><PlainText>true</PlainText></Password></LocalAccount></LocalAccounts></UserAccounts>
			<AutoLogon><Enabled>true</Enabled><LogonCount>1</LogonCount><Username>mine</Username><Password><Value>e2e-only</Value><PlainText>true</PlainText></Password></AutoLogon>
		</component>
	</settings>
</unattend>`

// TestZeroTouchAnswerFile: an answer file of one's own names a disk by its number. When that is not the one that somebody has
// picked, nothing gets erased; when it is, Windows 10 installs itself, here with BIOS.
func TestZeroTouchAnswerFile(t *testing.T) {
	n, logs, api, id := zeroTouchNet(t, win10)
	text, _ := json.Marshal(strings.ReplaceAll(ownAnswers, "ATTRIBUTES", `processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS"`))
	api(t, "POST", "/install/answer-files", `{"name":"mine","text":`+string(text)+`}`)
	data, sum := n.dataDisk(t)
	before := sum()
	disk := n.path("disk.img")
	if out, err := exec.Command("truncate", "-s", "64G", disk).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	vm, ip := n.clientHW(t, false, 4096, "e1000e", "-cpu", "host", "-smp", "4", "-machine", "q35",
		"-drive", "if=none,id=data,format=raw,file="+data, "-device", "ide-hd,drive=data,bus=ide.0,serial=E2EKEEP1,bootindex=3",
		"-drive", "if=none,id=d0,format=raw,discard=unmap,file="+disk, "-device", "ide-hd,drive=d0,bus=ide.1,serial=E2EERASE,bootindex=2")
	mac, menu := fmt.Sprintf("52:54:00:99:00:%02x", macs.Load()), fetched(ip, "/client/next", "200")
	reset := func() {
		menus := logs.count(menu)
		n.monitor(t, vm, "system_reset")
		logs.waitN(t, "the menu", menus+1, 180*time.Second, menu)
	}
	logs.wait(t, "menu", 180*time.Second, menu)
	api(t, "PUT", "/v1/machines/"+mac, `{"next":"hwinfo"}`)
	n.monitor(t, vm, "system_reset")
	key := func(serial string) (key string) {
		for range 180 {
			if m := regexp.MustCompile(`"key":("[^"]*\|` + serial + `")`).FindStringSubmatch(api(t, "GET", "/install/plans", "")); m != nil {
				return m[1]
			}
			time.Sleep(time.Second)
		}
		t.Fatalf("no disk %s: %s", serial, api(t, "GET", "/install/plans", ""))
		return ""
	}
	key("E2EERASE")
	image := regexp.MustCompile(`"next":"` + id + `/unattended","image":"(file:\w+)"`).FindStringSubmatch(api(t, "GET", "/install/plans", ""))
	if image == nil {
		t.Fatalf("no answer file: %s", api(t, "GET", "/install/plans", ""))
	}
	allow := func(serial string) {
		t.Helper()
		api(t, "POST", "/install/plans", `{"confirm":true,"next":"`+id+`/unattended","image":"`+image[1]+`","machines":[{"mac":"`+mac+`","disk":`+key(serial)+`}]}`)
		reset()
	}
	reset()
	allow("E2EKEEP1")
	offer := n.installState(t, vm, mac, "waiting", 15*time.Minute)
	t.Logf("%s", regexp.MustCompile(`"disks":.*?\],"keymaps"`).FindString(offer))
	time.Sleep(20 * time.Second)
	n.screendump(t, vm, vm+"-refused")
	if s := api(t, "GET", "/v1/machines", ""); !strings.Contains(s, "the answer file erases Disk 1, and the picked disk is Disk 0") || strings.Contains(s, `"plan"`) {
		t.Fatalf("it does not say why: %s", s)
	}
	if sum() != before {
		t.Fatal("the disk with data has changed")
	}
	reset()
	time.Sleep(20 * time.Second) // the installer that waited is forgotten
	allow("E2EERASE")
	start := time.Now()
	menus := logs.count(menu)
	for shots := 1; logs.count(menu) == menus; shots++ {
		if time.Since(start) > 75*time.Minute {
			t.Fatal("not copied")
		}
		time.Sleep(20 * time.Second)
		n.screendump(t, vm, fmt.Sprintf("%s-%02d", vm, min(shots, 12)))
	}
	t.Logf("files copied after %s: %s", time.Since(start).Round(time.Second), api(t, "GET", "/install/"+mac, ""))
	n.still(t, vm, 2*time.Minute)
	t.Logf("after %s: %s", time.Since(start).Round(time.Second), n.screendump(t, vm, vm+"-desktop"))
	if sum() != before {
		t.Error("the disk with data has changed")
	}
	if s := api(t, "GET", "/v1/machines", ""); strings.Contains(s, `"plan"`) || strings.Contains(s, `"stopped"`) {
		t.Errorf("after the installation: %s", s)
	}
}
