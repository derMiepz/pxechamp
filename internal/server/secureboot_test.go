package server

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/foxboron/go-uefi/authenticode"
	"github.com/wubbl0rz/pxechamp/ipxe"
)

// The signed files are those of the releases (ipxe/signed.sh): a changed one starts nowhere.
func TestSignedFiles(t *testing.T) {
	for name, want := range map[string]string{
		signedShim:           "5eecca2780bd49c900565e124516a1bd666ec5e012825f34991b6ba1ef2fa6cf",
		"snponly-signed.efi": "b1e67c3e4a1e8708ddfd0079ad4505e3a02245acb55ee9a95437ab3c507be82a",
		"mmx64.efi":          "ccb0c430608f453398c8f97004a97aadbafeade952740822bee616fff2aa9b7f",
	} {
		b, err := ipxe.Files.ReadFile("signed/" + name)
		if err != nil || sum256(b) != want {
			t.Errorf("%s: %s %v, want %s", name, sum256(b), err, want)
		}
	}
	if v, _ := ipxe.Files.ReadFile("signed/snponly-signed.efi"); ipxeVersionHex != ipxeVersion(v) {
		t.Error("the signed iPXE is of another version than ours")
	}
}

// Only with the setting does the menu know about Secure Boot. Then an image without a signature
// is a line that nobody can pick, and a next boot of it says why it does not start.
func TestSecureBootMenu(t *testing.T) {
	entries, _ := loadEntries("")
	data := t.TempDir()
	install(t, data, "debian-trixie", "13.8")
	install(t, data, "debian-bookworm", "12.15") // from before its shim
	install(t, data, "memtest", "9.20")
	shim := filepath.Join(data, "entries/debian-trixie/current/debian-installer/amd64")
	os.MkdirAll(shim, 0o755)
	os.WriteFile(filepath.Join(shim, "bootnetx64.efi"), nil, 0o644)
	menu := func(opt menuOptions) string {
		t.Helper()
		var b bytes.Buffer
		if err := writeMenu(&b, net.IPv4(10, 99, 0, 2), "http://s", entries, data, opt); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	if m := menu(menuOptions{}); strings.Contains(m, "signed") || strings.Contains(m, "mode}") {
		t.Errorf("Secure Boot is off, but in the menu:\n%s", m)
	}
	const start = "&& goto own ||\n"
	m := menu(menuOptions{SecureBoot: true})
	for _, want := range []string{
		"iseq ${mode} efi || isset ${enrolled} && imgfetch --timeout 10000 --name pxechamp.efi tftp://10.99.0.2/snponly.efi " + start,
		"chain --autofree pxechamp.efi dhcp ${}&& imgfetch --timeout 10000 --name menu http://s/boot.ipxe?own=1 ${}|| exit 1 ${}&& chain --autofree menu ${}|| exit 0 && exit 1 || goto signed\n", "\n:signed\n",
		"\nitem local Boot from local disk\n", "\nitem netinfo Network info\n", "\nitem debian-trixie Debian Trixie 13.8 ${} ${adv}\n",
		"\niseq ${mode} signed || item debian-bookworm Debian Bookworm 12.15 ${} ${adv}\niseq ${mode} signed && item --gap Debian Bookworm 12.15 (needs Secure Boot off) ||\n",
		"\niseq ${mode} signed || item debian-bookworm/rescue-mode Rescue mode\n",
		"\niseq ${mode} efi && item uefi-shell UEFI Shell ||\niseq ${mode} signed && item --gap UEFI Shell (needs Secure Boot off) ||\n",
		"\n:memtest\niseq ${mode} signed && goto unsigned ||\nkernel ", "\n:debian-bookworm/rescue-mode\niseq ${mode} signed && goto unsigned ||\n",
		"\n:debian-trixie\nkernel ", "\n:unsigned\n",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("the menu lacks %q:\n%s", want, m)
		}
	}
	const enroll = "iseq ${mode} signed && item /enroll "
	const secure = "&platform=${platform}&secure=${mode}${enrolled}&"
	if strings.Contains(m, enroll) || strings.Contains(m, "/client/key") || strings.Contains(m, secure) {
		t.Errorf("there is no key, but in the menu:\n%s", m)
	}
	m = menu(menuOptions{SecureBoot: true, Key: true})
	for _, want := range []string{enroll, secure, "/client/key##params ||\n", "\n:/enroll\n"} {
		if !strings.Contains(m, want) {
			t.Errorf("the menu lacks %q:\n%s", want, m)
		}
	}
	if m := menu(menuOptions{SecureBoot: true, Own: true, Key: true}); strings.Contains(m, enroll) || strings.Contains(m, secure) {
		t.Error("ours runs with Secure Boot on, so the key is enrolled")
	}
	if m := menu(menuOptions{SecureBoot: true, Own: true}); strings.Contains(m, start) || strings.Contains(m, "\n:signed\n") || !strings.Contains(m, "\nset own ?own=1\n") {
		t.Errorf("ours starts itself again:\n%s", m)
	}
}

// On until somebody turns it off, and then it stays off.
func TestSecureBootSetting(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	ts.want(t, c, "GET", "/api/state", "", 200, `"secure_boot":true,`)
	if f := uefiFile(ts.app.db); f != signedShim {
		t.Errorf("at first UEFI gets %s", f)
	}
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":5,"secure_boot":false}`, 204, "")
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":6}`, 204, "") // keeps it
	ts.want(t, c, "GET", "/api/state", "", 200, `"secure_boot":false,`)
	if f := uefiFile(ts.app.db); f != "snponly.efi" || strings.Contains(ts.menu(t), "goto own ||") {
		t.Errorf("without Secure Boot UEFI gets %s and the menu:\n%s", f, ts.menu(t))
	}
	ts.want(t, c, "PUT", "/api/settings", `{"update_time":"04:00","menu_timeout":6,"secure_boot":true}`, 204, "")
	if m := ts.menu(t); !strings.Contains(m, "goto own ||") {
		t.Errorf("the menu does not start our iPXE:\n%s", m)
	}
	if _, m := ts.call(t, c, "GET", "/boot.ipxe?own=1", ""); strings.Contains(m, "goto own ||") {
		t.Errorf("our iPXE starts itself again:\n%s", m)
	}
}

// The key is made once and stays the same. Only the certificate leaves the data directory.
func TestSecureBootKey(t *testing.T) {
	ts := newTestApp(t)
	c, file := ts.loggedIn(t), filepath.Join(ts.app.about.Data, keyFile)
	plain, _ := ipxe.Files.ReadFile("bin/snponly.efi")
	setSetting(ts.app.db, "secure_boot", "false")
	ts.want(t, c, "GET", "/client/pxechamp.cer", "", 404, "")
	ts.want(t, c, "GET", "/api/state", "", 200, `"secure_boot_key":""`)
	if _, err := os.Stat(file); err == nil || !bytes.Equal(ts.app.ownIPXE(), plain) {
		t.Error("there is a key without the setting")
	}
	setSetting(ts.app.db, "secure_boot", "true")
	k := ts.app.secureKey()
	st, err := os.Stat(file)
	if k == nil || err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key %v, file %v %v", k, st, err)
	}
	ts.want(t, c, "GET", "/client/pxechamp.cer", "", 200, string(k.cert.Raw))
	ts.want(t, c, "GET", "/api/state", "", 200, `"secure_boot_key":"`+k.fingerprint()+`"`)
	secret, _ := os.ReadFile(file)
	for _, path := range []string{"/" + keyFile, "/custom/" + keyFile, "/custom/../" + keyFile, "/custom/%2e%2e/" + keyFile, "/files/local/" + keyFile, "/api/state"} {
		if _, body := ts.call(t, c, "GET", path, ""); strings.Contains(body, "PRIVATE KEY") || strings.Contains(body, string(secret[100:160])) {
			t.Errorf("GET %s gives the private key away", path)
		}
	}
	if again, err := loadKey(ts.app.about.Data); err != nil || !again.cert.Equal(k.cert) {
		t.Errorf("another key after a restart: %v", err)
	}

	valid := func(efi []byte, cert *x509.Certificate) bool {
		p, err := authenticode.Parse(bytes.NewReader(efi))
		if err != nil {
			return false
		}
		ok, err := p.Verify(cert)
		return ok && err == nil
	}
	other, err := loadKey(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Clone(k.ipxe)
	changed[len(plain)/2] ^= 1
	if !valid(ts.app.ownIPXE(), k.cert) || valid(plain, k.cert) || valid(changed, k.cert) || valid(k.ipxe, other.cert) {
		t.Error("the signature of our iPXE is wrong, or one that is wrong counts")
	}

	for want, list := range map[string][]byte{"set enrolled 1": append([]byte("other keys"), k.cert.Raw...), "": other.cert.Raw} {
		res, err := http.PostForm(ts.URL+"/client/key", url.Values{"keys": {hex.EncodeToString(list)}})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if got := strings.TrimSpace(strings.TrimPrefix(string(b), "#!ipxe\n")); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}

	os.WriteFile(file, []byte("broken"), 0o600)
	if _, err := loadKey(ts.app.about.Data); err == nil {
		t.Error("a broken key is no error")
	}

	// a key that cannot be made or read: machines boot as without one
	ts = newTestApp(t)
	os.WriteFile(filepath.Join(ts.app.about.Data, keyFile), []byte("broken"), 0o600)
	if m := ts.menu(t); !bytes.Equal(ts.app.ownIPXE(), plain) || !strings.Contains(m, "goto own ||") || strings.Contains(m, "/enroll") {
		t.Errorf("without a key the menu is:\n%s", m)
	}
}

// extract takes the shim by itself. An installed image without it is downloaded again.
func TestShim(t *testing.T) {
	u := newTestUpstream(t)
	files := map[string]string{"./boot/vmlinuz": "kernel", "./boot/initrd.img": "initrd", "./EFI/BOOT/bootx64.efi": "shim"}
	tgz := makeTar(t, files, "gz")
	u.release("1.0", "tool.tar.gz", tgz, sum256(tgz))
	data := t.TempDir()
	for _, yaml := range []string{toolYAML, toolYAML + "shim: EFI/BOOT/bootx64.efi\n"} {
		e := testEntry(t, u.URL, yaml)
		if e.signed(data) {
			t.Error("signed without a shim")
		}
		if _, err := updateEntry(context.Background(), data, e, func(string, int64, int64) {}); err != nil || e.signed(data) != (e.Shim != "") {
			t.Errorf("shim %q: signed %v, %v", e.Shim, e.signed(data), err)
		}
	}
	lines, _ := testEntry(t, u.URL, toolYAML+"shim: EFI/BOOT/bootx64.efi\n").ipxe("http://s", "")
	if !strings.HasSuffix(lines, "\nshim --timeout 60000 http://s/EFI/BOOT/bootx64.efi ||\nboot || goto failed\n") {
		t.Errorf("got %s", lines)
	}

	entries, _ := loadEntries("")
	var signed []string
	for _, e := range menuOrder(entries) {
		if e.Shim != "" || e.SecureBoot {
			signed = append(signed, e.ID)
		}
	}
	if want := strings.Fields("local quick-install almalinux-10 almalinux-9 almalinux-8 debian-trixie debian-bookworm debian-forky debian-sid fedora fedora-rawhide home-assistant kde-neon mint opensuse-leap opensuse-tumbleweed oraclelinux-10 proxmox-backup-server proxmox-datacenter-manager proxmox-mail-gateway proxmox " +
		"rockylinux-10 rockylinux-9 rockylinux-8 ubuntu-server-26.04 ubuntu-server-24.04 ubuntu-server ubuntu-desktop-26.04 ubuntu-desktop " +
		"windows-10-pro windows-11-pro windows-server-2019 windows-server-2022 windows-server-2025 clonezilla grml rescuezilla start-system tails gparted hwinfo netinfo"); !slices.Equal(signed, want) {
		t.Errorf("with Secure Boot start %q, want %q", signed, want)
	}
}
