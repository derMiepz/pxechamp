package server

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/dlclark/regexp2/v2"
	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
)

// upstream answers every request from testdata/upstream/HOST/PATH (index.html for a
// folder, "-" for ":"), the pages recorded from the real upstreams.
type upstream struct{}

func (upstream) RoundTrip(r *http.Request) (*http.Response, error) {
	p := filepath.Join("testdata/upstream", r.URL.Host, filepath.FromSlash(strings.ReplaceAll(r.URL.Path, ":", "-")))
	if strings.HasSuffix(r.URL.Path, "/") {
		p = filepath.Join(p, "index.html")
	}
	rec := httptest.NewRecorder()
	if to := redirects[r.URL.Host+r.URL.Path+"?"+r.URL.Query().Get("linkid")+r.URL.Query().Get("LinkID")+strings.TrimPrefix(r.URL.Query().Get("culture"), "en-us")]; to != "" {
		rec.Header().Set("Location", to)
		rec.WriteHeader(http.StatusFound)
	} else if r.Method == http.MethodHead && strings.HasSuffix(p, ".iso") {
		rec.WriteHeader(http.StatusOK)
	} else if b, err := os.ReadFile(p); err != nil {
		rec.WriteHeader(http.StatusNotFound)
	} else {
		rec.Write(b)
	}
	res := rec.Result()
	res.Request = r
	return res, nil
}

const evalISO = "https://software-static.download.prss.microsoft.com/dbazure/26100.32230.260111-0550.lt_release_svc_refresh_SERVER_EVAL_x64FRE_"

// The older ones of the Evaluation Center.
const (
	eval2022 = "https://software-static.download.prss.microsoft.com/sg/download/888969d5-f34g-4e03-ac9d-1f9786c66749/"
	eval2019 = "https://software-static.download.prss.microsoft.com/dbazure/988969d5-f34g-4e03-ac9d-1f9786c66749/"
)

// The catalogue in testdata was made by the packer of internal/cab, with a few lines like the
// ones of Microsoft.
const catalogueESD = "http://dl.delivery.mp.microsoft.com/files/CLIENTCONSUMER_RET_x64FRE_"

// redirects of the upstreams, by HOST/PATH?linkid and the culture, when that is not en-us
var redirects = map[string]string{
	"http.kali.org/dists/kali-rolling/main/installer-amd64/current/images/SHA256SUMS?": "https://http.kali.org/dists/kali-dev/main/installer-amd64/20261221+kali1+b1/images/SHA256SUMS",
	"go.microsoft.com/fwlink/?2345730":                                                 evalISO + "en-us.iso",
	"go.microsoft.com/fwlink/?2345827":                                                 evalISO + "de-de.iso",
	"go.microsoft.com/fwlink/p/?2195280":                                               eval2022 + "SERVER_EVAL_x64FRE_en-us.iso",
	"go.microsoft.com/fwlink/p/?2195280ru-ru":                                          eval2022 + "SERVER_EVAL_x64FRE_ru-ru.iso",
	"go.microsoft.com/fwlink/p/?2195167":                                               eval2019 + "17763.3650.221105-1748.rs5_release_svc_refresh_SERVER_EVAL_x64FRE_en-us.iso",
	"go.microsoft.com/fwlink/p/?2195167it-it":                                          eval2019 + "7763.3650.221105-1748.rs5_release_svc_refresh_SERVER_EVAL_x64FRE_it-it.iso",
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func withTransport(t *testing.T, rt http.RoundTripper) {
	old := httpClient.Transport
	httpClient.Transport = rt
	t.Cleanup(func() { httpClient.Transport = old })
}

func runJS(t *testing.T, js string) (*Resolved, []string, error) {
	t.Helper()
	var logs []string
	r, err := resolve(context.Background(), &Entry{ID: "test", Resolve: js}, func(s string) { logs = append(logs, s) })
	return r, logs, err
}

func TestResolveEntries(t *testing.T) {
	withTransport(t, upstream{})
	entries, err := loadEntries("")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{ // ID → version, url, checksum of the first file
		"debian-trixie":       "13.8 https://deb.debian.org/debian/dists/trixie/main/installer-amd64/current/images/netboot/netboot.tar.gz d458e18257374a123a507c20b64d1f4706cd2a4495401a140b9c4407925c7796",
		"debian-bookworm":     "12.15 https://deb.debian.org/debian/dists/bookworm/main/installer-amd64/current/images/netboot/netboot.tar.gz",
		"debian-forky":        "2026-12-21 https://d-i.debian.org/daily-images/amd64/20261221-00:19/netboot/netboot.tar.gz e904ba4c54c96d01c2df267ed62d13ced6879dc67b4eaf2e3dba1ef7a4502fbd",
		"debian-sid":          "2026-12-21 https://d-i.debian.org/daily-images/amd64/20261221-00:19/netboot/netboot.tar.gz e904ba4c54c96d01c2df267ed62d13ced6879dc67b4eaf2e3dba1ef7a4502fbd",
		"quick-install":       "20261220-9546v https://cloud.debian.org/images/cloud/trixie/20261217-2695/debian-13-generic-amd64-20261217-2695.qcow2 9f1a8c1fbca490070086a4c815400a9e6da6815aabe14cc855f295177feb51b4d24eb88beeafcd8979231f7b0571b03cea264aa4a1c4eb8e18fcbcf8fb953c96",
		"systemrescue":        "13.04 https://fastly-cdn.system-rescue.org/releases/13.04/systemrescue-13.04-amd64.iso https://www.system-rescue.org/releases/13.04/systemrescue-13.04-amd64.iso.asc",
		"systemrescue-zfs":    "13.02+2.4.4 https://github.com/nchevsky/systemrescue-zfs/releases/download/v13.02%2B2.4.2/systemrescue%2Bzfs-13.02%2B2.4.4-amd64.iso https://github.com/nchevsky/systemrescue-zfs/releases/download/v13.02%2B2.4.2/systemrescue%2Bzfs-13.02%2B2.4.4-amd64.iso.sha256",
		"clonezilla":          "3.3.5-12 https://downloads.sourceforge.net/clonezilla/clonezilla-live-3.3.5-12-amd64.zip 9a0dade24ef0a8c8320d0389936b16fc0d08f05bb684be679c80ae96570e17dd",
		"grml":                "2026.12 https://download.grml.org/grml-full-2026.12-amd64.iso https://download.grml.org/grml-full-2026.12-amd64.iso.asc",
		"freebsd":             "15.2 https://download.freebsd.org/releases/amd64/amd64/ISO-IMAGES/15.2/FreeBSD-15.2-RELEASE-amd64-bootonly.iso 2ca5341a068df0be1e5f29fccf558403799693eb7466da22bddceda223bd6415",
		"alpine":              "3.25.1 https://dl-cdn.alpinelinux.org/alpine/v3.25/releases/x86_64/alpine-netboot-3.25.1-x86_64.tar.gz d5bb8a55d95e9f3afd7d69460bf4cf3ec7e53a9d5d62883a205162ecf0316221",
		"archlinux":           "2026.12.01 https://geo.mirror.pkgbuild.com/iso/2026.12.01/archlinux-2026.12.01-x86_64.iso f8afaefe7db7f33017f6b510526f565867b4482977c68e8b2d3b6471f274f468",
		"opensuse-leap":       "16.1 https://download.opensuse.org/distribution/openSUSE-stable/offline/Leap-16.1-online-installer-x86_64.install.iso https://download.opensuse.org/distribution/openSUSE-stable/offline/Leap-16.1-online-installer-x86_64.install.iso.sha512",
		"opensuse-tumbleweed": "20261221 https://download.opensuse.org/tumbleweed/repo/oss/boot/x86_64/arphic-uming-fonts.rpm 78941b792e8f4bfdcd6615917369db05de854889e9e828296938b227afc278eb",
		"nixos":               "26.11.3221 https://cache.nixos.org/nar/0yrlsvz1l6x9zznzzx7py7b0xp2k8l7k7rgl47h21p21r9q4i9av.nar.zst e01e89e6b6d82f4ed6a0915a1c245bacb6e39455890d39f9dba8c5aafe32f526",
		"endeavouros":         "2026.08.15 https://mirror.alpix.eu/endeavouros/iso/EndeavourOS_Titan-Nova-2026.08.15.iso 3f83bd745e9d5d518bdf6fc9a24092fb5347da449a6e109c6572bf999097b8b548c4cf1848fdfb3c7c2823f558c3f5b51a127060d9c5b81b9ad89b4041bee7fa",
		"omarchy":             "4.6.3 https://iso.omarchy.org/omarchy-4.6.3-x86.iso c96912857727a267c074d984a5a6c86a3aa0665dd790a410ac64c2bc88472272",
		"kde-neon":            "20261025-1825 https://files.kde.org/neon/images/desk/user/20261025-1825/neon-user-desk-20261025-1825.iso https://files.kde.org/neon/images/desk/user/20261025-1825/neon-user-desk-20261025-1825.iso.sig",
		"slackware":           "15.0 https://mirrors.slackware.com/slackware/slackware64-15.0/kernels/huge.s/bzImage https://mirrors.slackware.com/slackware/slackware64-15.0/kernels/huge.s/bzImage.sha256",
		"artix":               "20261104 https://mirrors.dotsrc.org/artix-linux/iso/artix-plasma-dinit-20261104-x86_64.iso https://mirrors.dotsrc.org/artix-linux/iso/artix-plasma-dinit-20261104-x86_64.iso.sig",
		"manjaro":             "26.1.0-260812 https://download.manjaro.org/kde/26.1.0/manjaro-kde-26.1.0-260812-linux71.iso https://download.manjaro.org/kde/26.1.0/manjaro-kde-26.1.0-260812-linux71.iso.sig",
		"cachyos":             "261123 https://mirror.cachyos.org/ISO/desktop/261123/cachyos-desktop-linux-261123.iso https://mirror.cachyos.org/ISO/desktop/261123/cachyos-desktop-linux-261123.iso.sig",
		"proxmox":             "9.3-1 https://enterprise.proxmox.com/iso/proxmox-ve_9.3-1.iso https://enterprise.proxmox.com/iso/proxmox-ve_9.3-1.iso.asc",
		"nobara":              "44-2026-12-11 https://nobara-images.nobaraproject.org/Nobara-44-Desktop-2026-12-11.iso https://nobara-images.nobaraproject.org/Nobara-44-Desktop-2026-12-11.iso.sha256sum",
		"gentoo":              "20261220T170102Z https://distfiles.gentoo.org/releases/amd64/autobuilds/20261220T170102Z/install-amd64-minimal-20261220T170102Z.iso https://distfiles.gentoo.org/releases/amd64/autobuilds/20261220T170102Z/install-amd64-minimal-20261220T170102Z.iso.asc",
		"void":                "20250202 https://repo-default.voidlinux.org/live/current/void-live-x86_64-20250202-xfce.iso 40ff378e6cbc74680b30eb0af0003af0abc750b2589f18d4733f9f30bcc79d5b",
		"openbsd":             "8.0 https://cdn.openbsd.org/pub/OpenBSD/8.0/amd64/cd80.iso f52aac4a19d1bb4a12712b4f169d0cfc41408a03f3a444d2e0e89886d2a2af51",
		"netbootxyz":          "3.0.3 https://github.com/netbootxyz/netboot.xyz/releases/download/3.0.3/netboot.xyz.iso https://github.com/netbootxyz/netboot.xyz/releases/download/3.0.3/netboot.xyz-sha256-checksums.txt",
		"gparted":             "1.8.1-6 https://downloads.sourceforge.net/gparted/gparted-live-1.8.1-6-amd64.zip cf910dff760d2bbd6d51160529952fa9f3fd80126bab6cd1842f2677508ae1ca",
		"rescuezilla":         "2.6.2 https://github.com/rescuezilla/rescuezilla/releases/download/2.6.2/rescuezilla-2.6.2-64bit.resolute.iso 20dfdad31d3da56b8dd3978159721f19071916f65e123003a850fdecec85ae3f",
		"shredos":             "2025.11_32 https://github.com/PartialVolume/shredos.x86_64/releases/download/v2025.11_32_x86-64_0.43.1/shredos-2025.11_32_x86-64_v0.43.1_20261010_lite.iso 84064283c005f6436c735bdb9568c451edb9c965606d2b4a120a7e111b31bbe1",
		"opnsense":            "26.7 https://pkg.opnsense.org/releases/mirror/OPNsense-26.7-dvd-amd64.iso.bz2 95cafedda6d5b22ce832e249dc2309110fbee19f813ad78cf28bb3d387186bfb",
		"truenas":             "27.0.1 https://iso.sys.truenas.net/TrueNAS-27/27.0.1/TrueNAS-27.0.1.iso d12b027bd75e93bed0bd98b4f3d7baec2e23a5a7c1780430fe28c5dd58de4502",
		"kali":                "2026-12-21 https://http.kali.org/dists/kali-dev/main/installer-amd64/20261221+kali1+b1/images/netboot/gtk/netboot.tar.gz 53d75445590d8d0e197c06ca525f4acc056921f45da494f4020b1e5500c8021f",
		"parrot":              "7.5 https://deb.parrot.sh/parrot/iso/7.5/Parrot-security-7.5_amd64.iso 37336807e077fa709fb4d8db75ada9dce0316b64e0badb046d21e0e99c369f97",
		"tails":               "7.19.1 https://download.tails.net/tails/stable/tails-amd64-7.19.1/tails-amd64-7.19.1.iso 26722e1b1505997e10a661834f3c7d9c26b9da2970abae4fc27f6b97f2b29c0e",
		"freedos":             "1.4 https://www.ibiblio.org/pub/micro/pc-stuff/freedos/files/distributions/1.4/FD14-LiveCD.zip 2020ff6bb681967fd6eff8f51ad2e5cd5ab4421165948cef4246e4f7fcaf6339",
		"tinkeros":            "5.25.2 https://github.com/tinkeros/TinkerOS/releases/download/5.25.2/TinkerOS_MemDisk_5.25.2.ISO.C 4d26b8bba24ce039b22af73d61e0b277e6f4ef54e1350c117467dd399f14bebc",
		"memtest":             "9.20 https://memtest.org/download/v9.20/mt86plus_9.20.binaries.zip https://memtest.org/download/v9.20/sha256sum.txt",
		"zfsbootmenu":         "3.1.0 https://github.com/zbm-dev/zfsbootmenu/releases/download/v3.1.0/zfsbootmenu-recovery-x86_64-v3.1.0-linux6.12.tar.gz 01d7836a523245e394f8b938ea45b48fb809281e7c2f85fc2b7bf2665161f4d8",
		"fedora":              "45 https://download.fedoraproject.org/pub/fedora/linux/releases/45/Everything/x86_64/iso/Fedora-Everything-netinst-x86_64-45-1.4.iso https://dl.fedoraproject.org/pub/fedora/linux/releases/45/Everything/x86_64/iso/Fedora-Everything-45-1.4-x86_64-CHECKSUM https://dl.fedoraproject.org/pub/fedora/linux/releases/45/Everything/x86_64/iso/Fedora-Everything-45-1.4-x86_64-CHECKSUM",
		"fedora-rawhide":      "2026-12-21 https://dl.fedoraproject.org/pub/fedora/linux/development/rawhide/Everything/x86_64/os/images/pxeboot/vmlinuz 9545d07541de0a2592d34a566fe8cf789033c9642955364289fbe00fcb16b6aa",
		"almalinux-10":        "10.3 https://repo.almalinux.org/almalinux/10/isos/x86_64/AlmaLinux-10.3-x86_64-boot.iso d842df0dca98a3bf79c84cfcce49505ba7a7f56f03dcb02639b8377410154f4d",
		"almalinux-9":         "9.9 https://repo.almalinux.org/almalinux/9/isos/x86_64/AlmaLinux-9.9-x86_64-boot.iso b42da86274caabc56294ab9bc37d1bb8b2298fcf4304dca40c21d4cfb938f651",
		"almalinux-8":         "8.10 https://repo.almalinux.org/almalinux/8/isos/x86_64/AlmaLinux-8.10-x86_64-boot.iso cc3e61faf2dd6c9c80d3beeb47eaaba235ac13fe1b617209c3c1e546528ccb99",
		"oraclelinux-10":      "10.3 https://yum.oracle.com/ISOS/OracleLinux/OL10/u3/x86_64/OracleLinux-R10-U3-x86_64-boot.iso https://linux.oracle.com/security/gpg/checksum/OracleLinux-R10-U3-Server-x86_64.checksum",
		"rockylinux-10":       "10.3 https://dl.rockylinux.org/pub/rocky/10/isos/x86_64/Rocky-10.3-x86_64-boot.iso 3018fdb8c0a648dbf3e13798b9afadae4f739b79d817b05d20277cfcb2dd7ada",
		"rockylinux-9":        "9.9 https://dl.rockylinux.org/pub/rocky/9/isos/x86_64/Rocky-9.9-x86_64-boot.iso 2fda244142dcf746dcbfb476acd66f3ca757081edfa560f907c125142c47617c",
		"rockylinux-8":        "8.10 https://dl.rockylinux.org/pub/rocky/8/isos/x86_64/Rocky-8.10-x86_64-boot.iso 5987b4b0bdbb3189e91248353d45e0bf37f05747b0ba746664a2d1e8e7936ed7",
		"windows-server-2025": "26100.32230 " + evalISO + "en-us.iso",
		"windows-server-2022": "20348.587 " + eval2022 + "SERVER_EVAL_x64FRE_en-us.iso",
		"windows-server-2019": "17763.3650 " + eval2019 + "17763.3650.",
		"windows-10-pro":      "19045.3803 http://dl.delivery.mp.microsoft.com/filestreamingservice/files/f7d48c2e-eb2c-4f13-97e1-45a08c90bcfe/19045.3803.",
		"windows-11-pro":      "26300.10251 " + catalogueESD + "en-us.esd 1111111111111111111111111111111111111111111111111111111111111111",

		"ubuntu-server-26.04":  "26.04.1 https://releases.ubuntu.com/26.04/ubuntu-26.04.1-live-server-amd64.iso https://releases.ubuntu.com/26.04/SHA256SUMS",
		"ubuntu-server-24.04":  "24.04.5 https://releases.ubuntu.com/24.04/ubuntu-24.04.5-live-server-amd64.iso https://releases.ubuntu.com/24.04/SHA256SUMS",
		"ubuntu-server-22.04":  "22.04.5 https://releases.ubuntu.com/22.04/ubuntu-22.04.5-live-server-amd64.iso https://releases.ubuntu.com/22.04/SHA256SUMS",
		"ubuntu-server":        "26.10 https://releases.ubuntu.com/26.10/ubuntu-26.10-live-server-amd64.iso https://releases.ubuntu.com/26.10/SHA256SUMS",
		"ubuntu-desktop-26.04": "26.04.1 https://releases.ubuntu.com/26.04/ubuntu-26.04.1-desktop-amd64.iso https://releases.ubuntu.com/26.04/SHA256SUMS",
		"ubuntu-desktop":       "26.10 https://releases.ubuntu.com/26.10/ubuntu-26.10-desktop-amd64.iso https://releases.ubuntu.com/26.10/SHA256SUMS",
		"mint":                 "27 https://mirrors.edge.kernel.org/linuxmint/stable/27/linuxmint-27-cinnamon-64bit.iso https://pub.linuxmint.io/stable/27/sha256sum.txt",

		"proxmox-backup-server":      "4.2-1 https://enterprise.proxmox.com/iso/proxmox-backup-server_4.2-1.iso https://enterprise.proxmox.com/iso/proxmox-backup-server_4.2-1.iso.asc",
		"proxmox-mail-gateway":       "9.1-1 https://enterprise.proxmox.com/iso/proxmox-mail-gateway_9.1-1.iso https://enterprise.proxmox.com/iso/proxmox-mail-gateway_9.1-1.iso.asc",
		"proxmox-datacenter-manager": "1.2-1 https://enterprise.proxmox.com/iso/proxmox-datacenter-manager_1.2-1.iso https://enterprise.proxmox.com/iso/proxmox-datacenter-manager_1.2-1.iso.asc",
	}
	for _, e := range entries {
		if e.Resolve == "" {
			continue
		}
		t.Run(e.ID, func(t *testing.T) {
			r, err := resolve(context.Background(), e, func(string) {})
			if err != nil {
				t.Fatal(err)
			}
			f := r.Files[0]
			got := strings.Join(strings.Fields(r.Version+" "+f.URL+" "+f.SHA256+f.SHA512+f.SumsURL+" "+f.SigURL), " ")
			if !strings.HasPrefix(got, want[e.ID]) {
				t.Errorf("got  %s\nwant %s", got, want[e.ID])
			}
			for _, f := range r.Files { // Debian does not sign its cloud images, and Home Assistant not with OpenPGP
				if want := (e.keys != nil || slices.Contains([]string{"nixos", "void", "openbsd", "zfsbootmenu"}, e.ID)) && !strings.HasPrefix(f.Name, "debian-") && f.Name != "homeassistant.img.xz"; f.signed != want {
					t.Errorf("%s: signed is %v, want %v", f.Name, f.signed, want)
				}
			}
		})
	}
}

// Another language is a version of its own, so that changing it downloads.
func TestResolveLanguage(t *testing.T) {
	withTransport(t, upstream{})
	entries, _ := loadEntries("")
	for id, want := range map[string]string{
		"windows-10-pro": "19045.3803-ja-jp http://dl.delivery.mp.microsoft.com/filestreamingservice/files/",
		server2025:       "26100.32230-de-de https://",
		// Microsoft's label of the one and the name of the other are wrong
		"windows-server-2022": "20348.587-ru-ru https://",
		"windows-server-2019": "17763.3650-it-it https://",
	} {
		sel, _ := selectEntries(entries, []string{id})
		e := *sel[0]
		_, e.language, _ = strings.Cut(strings.Fields(want)[0], "-")
		r, err := resolve(context.Background(), &e, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		if f := r.Files[0]; !strings.HasPrefix(r.Version+" "+f.URL, want) || !strings.Contains(strings.ToLower(f.URL), "_"+e.language+".") || id == "windows-10-pro" && len(f.SHA1) != 40 {
			t.Errorf("%s: %s %+v", id, r.Version, f)
		}
	}
}

// Without a system there are only the kernel and its drivers, for entries/hwinfo.
func TestResolveQuickInstallNoSystem(t *testing.T) {
	withTransport(t, upstream{})
	entries, _ := loadEntries("")
	sel, _ := selectEntries(entries, []string{"quick-install"})
	e := *sel[0]
	e.Options = e.picked("")
	r, err := resolve(context.Background(), &e, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(r.Version, "7.3.8-") || slices.ContainsFunc(r.Files, func(f File) bool { return strings.HasSuffix(f.Name, ".qcow2") }) {
		t.Errorf("%s %+v", r.Version, r.Files)
	}
}

// Quick install takes the newest kernel that has all its drivers in the list, and none without them.
func TestResolveQuickInstallKernel(t *testing.T) {
	entries, _ := loadEntries("")
	e, _ := selectEntries(entries, []string{"quick-install"})
	maker := pgpKey(t, packet.Config{})
	e[0].keys = append(e[0].keys, maker)
	for gone, want := range map[string]string{"": "7.3.8", "nic-modules-7.3.8": "7.3.4", "nic-modules": ""} {
		withTransport(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			const list = "/debian/dists/trixie-backports/main/debian-installer/binary-amd64/Packages.xz"
			packed, _ := os.ReadFile("testdata/upstream/deb.debian.org" + list)
			z, _ := xz.NewReader(bytes.NewReader(packed))
			b, _ := io.ReadAll(z)
			b = bytes.ReplaceAll(b, []byte("Package: "+gone), []byte("Package: other"))
			res, err := upstream{}.RoundTrip(r)
			switch {
			case gone == "":
			case r.URL.Path == list:
				res.Body = io.NopCloser(bytes.NewReader(b))
			case strings.HasSuffix(r.URL.Path, "/trixie-backports/InRelease"):
				res.Body = io.NopCloser(strings.NewReader(signInline(t, maker, "\n "+sum256(b)+" 1 main/debian-installer/binary-amd64/Packages.xz\n")))
			}
			return res, err
		}))
		r, err := resolve(context.Background(), e[0], func(string) {})
		if want == "" {
			if err == nil || !strings.Contains(err.Error(), "no kernel with all its drivers") {
				t.Errorf("without %s: %v", gone, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range r.Files {
			if f.Name == "linux" && f.Member == "" || strings.HasSuffix(f.Name, ".udeb") && !strings.Contains(f.URL, "-"+want+"+deb13-amd64-di_") {
				t.Errorf("without %q: %+v, want %s", gone, f, want)
			}
		}
	}
}

// Hydra is asked only for a new version, and what the cache says counts only with its signature.
func TestResolveNixOS(t *testing.T) {
	entries, _ := loadEntries("")
	sel, _ := selectEntries(entries, []string{"nixos"})
	e := *sel[0]
	for _, c := range []struct {
		old, new string
		want     error
	}{
		{"", "", nil},
		{"NarHash: sha256:0", "NarHash: sha256:1", errSignature},
		{"NarSize: ", "NarSize: 1", errSignature},
		{"/nix/store/", "/nix/store/1", errSignature}, // another file of the cache
		{"cache.nixos.org-1:", "cache.nixos.org-2:", errNewKey},
		{"Sig: ", "Old: ", errNoSignature},
	} {
		withTransport(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			res, err := upstream{}.RoundTrip(r)
			if strings.HasSuffix(r.URL.Path, ".narinfo") {
				b, _ := io.ReadAll(res.Body)
				res.Body = io.NopCloser(strings.NewReader(strings.Replace(string(b), c.old, c.new, 1)))
			}
			return res, err
		}))
		r, err := resolve(context.Background(), &e, func(string) {})
		if err != c.want {
			t.Errorf("%q: %v, want %v", c.new, err, c.want)
		}
		if err != nil {
			continue
		}
		e.installed = r.Version
		withTransport(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "hydra.nixos.org" {
				t.Errorf("asked %s for the installed version", r.URL)
			}
			return upstream{}.RoundTrip(r)
		}))
		if _, err := resolve(context.Background(), &e, func(string) {}); err != nil {
			t.Error(err)
		}
		e.installed = ""
	}
	var packed bytes.Buffer
	z, _ := zstd.NewWriter(&packed)
	z.Write([]byte("text"))
	z.Close()
	name := filepath.Join(t.TempDir(), "x.nar.zst")
	os.WriteFile(name, packed.Bytes(), 0o644)
	if err := checkNAR(name, sum256([]byte("text"))); err != nil {
		t.Error(err)
	}
	if err := checkNAR(name, sum256([]byte("other"))); err != errSignature {
		t.Errorf("another archive: %v", err)
	}
}

// The files come from the mirror Fedora names, unless that has another build than Fedora itself.
func TestResolveFedoraMirror(t *testing.T) {
	entries, _ := loadEntries("")
	e, _ := selectEntries(entries, []string{"fedora-rawhide"})
	const tree = "/pub/fedora/linux/development/rawhide/Everything/x86_64/os/"
	for build, from := range map[string]string{"": "http://mirror.test", "older": "https://dl.fedoraproject.org"} {
		withTransport(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			switch r.URL.Host {
			case "download.fedoraproject.org":
				rec.Header().Set("Location", "http://mirror.test"+r.URL.Path)
				rec.WriteHeader(http.StatusFound)
			case "mirror.test":
				b, _ := os.ReadFile("testdata/upstream/dl.fedoraproject.org" + r.URL.Path)
				rec.Write(append(b, build...))
			default:
				return upstream{}.RoundTrip(r)
			}
			res := rec.Result()
			res.Request = r
			return res, nil
		}))
		r, err := resolve(context.Background(), e[0], func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		for i, f := range []string{"images/pxeboot/vmlinuz", "images/pxeboot/initrd.img", "images/install.img"} {
			if r.Files[i].URL != from+tree+f || len(r.Files[i].SHA256) != 64 {
				t.Errorf("%q: %+v, want %s from %s", build, r.Files[i], f, from)
			}
		}
	}
}

func TestResolveSystemRescueZFSName(t *testing.T) {
	withTransport(t, upstream{})
	entries, _ := loadEntries("")
	e, _ := selectEntries(entries, []string{"systemrescue-zfs", "netbootxyz"})
	r, _ := resolve(context.Background(), e[0], func(string) {})
	if r == nil || r.Files[0].Name != "systemrescue+zfs-13.02+2.4.4-amd64.iso" {
		t.Errorf("name from the escaped url: %+v", r)
	}
	r, _ = resolve(context.Background(), e[1], func(string) {})
	if r == nil || len(r.Files) != 2 || r.Files[1].Name != "netboot.xyz-snp.efi" {
		t.Errorf("netbootxyz files: %+v", r)
	}
}

// The link of the Evaluation Center leads elsewhere, say to a sign-in page.
func TestResolveWindowsServerLink(t *testing.T) {
	withTransport(t, upstream{})
	entries, _ := loadEntries("")
	e, _ := selectEntries(entries, []string{"windows-server-2025"})
	const link = "go.microsoft.com/fwlink/?2345730"
	redirects[link] = "https://example.com/iso/26100.1.x_SERVER_EVAL_x64FRE_en-us.iso"
	defer func() { redirects[link] = evalISO + "en-us.iso" }()
	if r, err := resolve(context.Background(), e[0], func(string) {}); err == nil || !strings.Contains(err.Error(), "not to the ISO") {
		t.Errorf("took %+v, %v", r, err)
	}
}

func TestResolveWindows11(t *testing.T) {
	withTransport(t, upstream{})
	entries, _ := loadEntries("")
	sel, _ := selectEntries(entries, []string{"windows-11-pro"})
	e := sel[0]
	r, err := resolve(context.Background(), e, func(string) {})
	if err != nil || r.Files[0].Name != esdName {
		t.Errorf("%+v %v", r, err)
	}
	for _, c := range []struct{ old, new, want string }{
		{`"Digest":"`, `"Digest":"x`, "checksum mismatch"},
		{"http://tlu.dl.delivery.mp.microsoft.com/", "http://example.com/", "not an address of Microsoft"},
		{"products.cab", "other.cab", "names no catalogue"},
	} {
		withTransport(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			res, err := upstream{}.RoundTrip(r)
			if r.URL.Host == updateService {
				if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("%s %s", r.Method, r.Header)
				}
				b, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(b), `"Products":"PN=Windows.Products.Cab.amd64`) {
					t.Errorf("asked %s", b)
				}
				b, _ = io.ReadAll(res.Body)
				res.Body = io.NopCloser(strings.NewReader(strings.Replace(string(b), c.old, c.new, 1)))
			}
			return res, err
		}))
		if r, err := resolve(context.Background(), e, func(string) {}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %+v %v, want %q", c.new, r, err, c.want)
		}
	}
}

// The kernels come from the release, whatever they are and however it names the files.
func TestResolveZFSBootMenu(t *testing.T) {
	entries, _ := loadEntries("")
	e, _ := selectEntries(entries, []string{"zfsbootmenu"})
	sum := strings.Repeat("0a", 32)
	pub, sign := signifyKey(t)
	e[0].Resolve = strings.Replace(e[0].Resolve, "[\"RW", "[\""+pub+"\", \"RW", 1)
	for want, names := range map[string][]string{
		"6.12 6.18 6.6":                nil, // as recorded
		"7.0 6.18":                     {"v4.0.0-linux7.0", "v4.0.0-linux6.18"},
		"6.1.127_1 6.12.11_1 6.6.74_1": {"v3.0.0-6.1.127_1", "v3.0.0-6.12.11_1", "v3.0.0-6.6.74_1"},
		"kernel":                       {"v2.3.0"},
	} {
		withTransport(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if names == nil || r.URL.Host != "github.com" {
				return upstream{}.RoundTrip(r)
			}
			list := ""
			for _, n := range names {
				for _, f := range []string{"recovery-x86_64-" + n + ".EFI", "recovery-x86_64-" + n + ".tar.gz", "release-x86_64-" + n + ".tar.gz"} {
					list += "SHA256 (zfsbootmenu-" + f + ") = " + sum + "\n"
				}
			}
			rec := httptest.NewRecorder()
			rec.WriteString(sign("Ed", list) + list)
			return rec.Result(), nil
		}))
		r, err := resolve(context.Background(), e[0], func(string) {})
		if err != nil {
			t.Fatalf("%s: %v", want, err)
		}
		var got []string
		for _, f := range r.Files {
			got = append(got, f.Variant)
			if !strings.HasPrefix(f.Name, "zfsbootmenu-recovery-") || !strings.HasSuffix(f.Name, ".tar.gz") || len(f.SHA256) != 64 {
				t.Errorf("file %+v", f)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("got %v, want %s", got, want)
		}
	}
	for _, v := range []string{"", "../x", "a/b", "same"} {
		js := `function resolve() { return {version: "1", files: ["a", "b"].map(n => ({url: "https://test.invalid/" + n, variant: "` + v + `"}))} }`
		if _, err := resolve(context.Background(), &Entry{ID: "x", Variants: "Linux", Resolve: js}, func(string) {}); err == nil || !strings.Contains(err.Error(), "the variant") {
			t.Errorf("variant %q twice: %v", v, err)
		}
	}
}

// TestUpdateServiceRoot: that host is trusted with the root of Microsoft and nothing else.
func TestUpdateServiceRoot(t *testing.T) {
	block, _ := pem.Decode(embedded("windows/microsoft-root-2011.pem"))
	if got := fmt.Sprintf("%X", sha256.Sum256(block.Bytes)); got != "847DF6A78497943F27FC72EB93F9A637320A02B561D0A91B09E87A7807ED7C61" {
		t.Errorf("the root has the SHA-256 %s", got)
	}
	// somebody else's certificate for that name
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{updateService}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(http.NotFoundHandler())
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	s.StartTLS()
	defer s.Close()
	dialed := false
	old := updateServiceTransport().DialContext
	defer func() { updateServiceTransport().DialContext = old }()
	updateServiceTransport().DialContext = func(context.Context, string, string) (net.Conn, error) {
		dialed = true
		return net.Dial("tcp", s.Listener.Addr().String())
	}
	_, err = httpClient.Get("https://" + updateService + "/")
	if !dialed || err == nil || !strings.Contains(err.Error(), "unknown authority") {
		t.Errorf("dialed %v, %v", dialed, err)
	}
	root, _ := x509.ParseCertificate(block.Bytes)
	only := x509.NewCertPool()
	only.AddCert(root)
	if !updateServiceTransport().TLSClientConfig.RootCAs.Equal(only) {
		t.Error("trusts more than the root of Microsoft")
	}
	if c := http.DefaultTransport.(*http.Transport).TLSClientConfig; c != nil && c.RootCAs != nil {
		t.Error("other hosts have other roots, too")
	}
}

func TestHostAPI(t *testing.T) {
	withTransport(t, upstream{})
	r, logs, err := runJS(t, `function resolve() {
		const page = http.get("https://test.invalid/page.html");
		const links = html.select(page, "ul.files a").map(a => a.attr("href")).filter(h => h.endsWith(".tar.gz"));
		const texts = html.select(page, "ul.files a").map(a => a.text());
		const versions = links.map(h => h.match(/tool-(.+)\.tar\.gz/)[1]);
		const j = http.json("https://test.invalid/data.json");
		const pm = globalThis.page.match("https://test.invalid/page.html", 'href="tool-(?P<v>[0-9.]+)\\.tar\\.gz"');
		log("texts", texts.join(","), "sorted", semver.sort(j.versions).join(","), "first", pm.v, pm[0]);
		return {version: semver.max(versions), url: "https://test.invalid/tool-" + semver.max(versions) + ".tar.gz"};
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != "1.10" || r.Files[0].Name != "tool-1.10.tar.gz" {
		t.Errorf("got %+v", r)
	}
	if want := `texts tool 1.9,tool 1.10,other sorted 1.2,1.9,1.10 first 1.9 href="tool-1.9.tar.gz"`; len(logs) != 1 || logs[0] != want {
		t.Errorf("log %q, want %q", logs, want)
	}
}

func TestHostAPIErrors(t *testing.T) {
	withTransport(t, upstream{})
	for _, c := range []struct{ js, want string }{
		{`function resolve() { return page.match("https://test.invalid/page.html", "nothing(?P<v>x)") }`, "no match for nothing"},
		{`function resolve() { return {version: page.match("https://test.invalid/page.html", "(t)(ool)-")[2]} }`, "resolve.js: resolve() returned no url"},
		{`function resolve() { return {} }`, `resolve.js: resolve() returned the version ""`},
		{`function resolve() { return http.get("https://test.invalid/missing") }`, "404 Not Found"},
		{`function resolve() { return {version: "../etc", url: "https://test.invalid/x"} }`, "the version"},
		{`function resolve() { return {version: "1", url: "file:///etc/passwd"} }`, "want http(s)"},
		{`function resolve() { return {version: "1", url: "https://test.invalid/x", name: "../x"} }`, "plain name"},
		{`function resolve() { return {version: "1"} }`, "no url"},
		{`function resolve() { return require("fs") }`, "require is not defined"},
		{`function resolve() { return semver.max([]) }`, "empty list"},
		{`var x = 1`, "no function resolve"},
	} {
		if _, _, err := runJS(t, c.js); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.js, err, c.want)
		}
	}
}

func TestHookTimeout(t *testing.T) {
	old := hookTimeout
	hookTimeout = 100 * time.Millisecond
	t.Cleanup(func() { hookTimeout = old })
	if _, _, err := runJS(t, `function resolve() { while (true) {} }`); err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Errorf("got %v, want a timeout", err)
	}
}

func TestHookBodyLimit(t *testing.T) {
	withTransport(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Write(make([]byte, hookMaxBody+1))
		return rec.Result(), nil
	}))
	if _, _, err := runJS(t, `function resolve() { return http.get("https://test.invalid/big") }`); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("got %v, want the size limit", err)
	}
}

func TestGitHubRateLimit(t *testing.T) {
	reset := time.Now().Add(30 * time.Minute)
	withTransport(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.Header().Set("X-RateLimit-Remaining", "0")
		rec.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
		rec.WriteHeader(http.StatusForbidden)
		return rec.Result(), nil
	}))
	_, _, err := runJS(t, `function resolve() { return github.latest("a/b", ".iso$") }`)
	if err == nil || !strings.Contains(err.Error(), "rate limit") || !strings.Contains(err.Error(), reset.Format("15:04")) {
		t.Errorf("got %v, want the rate limit with its reset time", err)
	}
}

func TestGitHubLatest(t *testing.T) {
	withTransport(t, upstream{})
	r, _, err := runJS(t, `function resolve() {
		const a = github.latest("netbootxyz/netboot.xyz", "^netboot\\.xyz\\.iso$");
		return {version: a.version, url: a.url, sha256: a.sha256};
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != "3.0.3" || r.Files[0].SHA256 != "2206b05c1c7a8ec7a7a4356dd5f811e19c8081d7d5e2bc856f1f3f4059c5fed1" {
		t.Errorf("got %+v", r)
	}
	if _, _, err := runJS(t, `function resolve() { return github.latest("netbootxyz/netboot.xyz", "^nothing$") }`); err == nil || !strings.Contains(err.Error(), "no asset matching") {
		t.Errorf("got %v", err)
	}
}

func TestSemverCompare(t *testing.T) {
	for _, c := range []struct{ a, b string }{
		{"1.9", "1.10"}, {"13.02", "13.02+2.4.4"}, {"13.02+2.4.4", "13.04"}, {"3.3.0-33", "3.3.5-11"}, {"251129", "261123"}, {"12.15", "13.8"},
	} {
		if semverCompare(c.a, c.b) >= 0 || semverCompare(c.b, c.a) <= 0 {
			t.Errorf("want %s < %s", c.a, c.b)
		}
	}
}

func TestRegexTimeout(t *testing.T) {
	defer func(d time.Duration) { regexp2.DefaultMatchTimeout = d }(regexp2.DefaultMatchTimeout)
	regexp2.DefaultMatchTimeout = 200 * time.Millisecond
	e := &Entry{ID: "x", Resolve: "function resolve() { return /(?=a)(a+)+$/.test('a'.repeat(40) + '!') }"}
	done := make(chan error, 1)
	go func() {
		_, err := resolve(context.Background(), e, func(string) {})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("no error")
		}
	case <-time.After(5 * time.Second):
		t.Error("the regular expression runs on")
	}
}

// resolve.js goes on with another address when the first one fails, and what it says about that is in the log of the server.
func TestResolveFallback(t *testing.T) {
	ts := newTestApp(t)
	var log safeBuffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(old)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/first/") {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, "7")
	}))
	defer s.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close() // nobody answers there
	writePlugin(t, ts.app.about.Data, "mine", map[string]string{"entry.yaml": jsYAML, "resolve.js": `function version() {
  for (const from of ["` + s.URL + `/first/v", "` + gone.URL + `/v", "` + s.URL + `/v"]) {
    try {
      return http.get(from);
    } catch (e) {
      log("not from there:", e);
    }
  }
}
function resolve() { return {version: version(), url: "` + s.URL + `/k"} }`})
	ts.app.plugins.scan()
	ts.app.upd.update(&job{ctx: context.Background()}, ts.app.upd.entry("mine"))
	if v := installed(ts.app.about.Data, "mine"); v != "7" {
		t.Errorf("installed is %q", v)
	}
	for _, want := range []string{`msg=update image=mine log="not from there: GoError: GET ` + s.URL + `/first/v: 404 Not Found`, "connection refused"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("no %s in\n%s", want, log.String())
		}
	}
}
