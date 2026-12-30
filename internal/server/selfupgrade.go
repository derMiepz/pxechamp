package server

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"golang.org/x/mod/semver"

	"github.com/wubbl0rz/pxechamp/internal/ui"
)

const selfUpgradeUsage = `Usage: pxechamp self-upgrade [options]

Replace this program by the newest release.

Options:
  --check       only say whether there is a newer release
  -y, --yes     do not ask
  -h, --help    show this help

Examples:
  sudo pxechamp self-upgrade
  pxechamp self-upgrade --check
`

// releaseKey signs SHA256SUMS of every release, and the packages.
var releaseKey []byte

// releases is where they are; tests set another address.
var releases = repo + "/releases"

func selfUpgrade(args []string) error {
	var check, yes *bool
	rest, err := parseFlags(os.Stdout, "self-upgrade", selfUpgradeUsage, args, func(fs *flag.FlagSet) {
		check, yes = fs.Bool("check", false, ""), fs.Bool("yes", false, "")
		fs.BoolVar(yes, "y", false, "")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError{"self-upgrade", "self-upgrade takes no arguments, not " + rest[0]}
	}
	exe, err := program()
	if err != nil {
		return err
	}
	switch by, command := installedBy(exe); by {
	case "container":
		return errors.New("this is a container: pull the new image and start it anew")
	case "package":
		return ui.Fix(errors.New(exe+" is from a package"), command)
	}
	v, name, sum, err := newestRelease()
	if err != nil {
		return err
	}
	if release != "" && !newerRelease(v) {
		fmt.Printf("%s is the newest release\n", version())
		return nil
	}
	if *check {
		fmt.Printf("%s is out%s\n  sudo pxechamp self-upgrade\n", v, ui.Aside("this is "+version()))
		return nil
	}
	if !*yes {
		if !ui.Terminal {
			return errors.New("no terminal to ask\n  pxechamp self-upgrade --yes")
		}
		fmt.Printf("%s → %s? [y/N] ", version(), v)
		if a, _ := bufio.NewReader(os.Stdin).ReadString('\n'); !strings.EqualFold(strings.TrimSpace(a), "y") {
			return nil
		}
	}
	p := newProgress("pxechamp " + v)
	err = replaceProgram(exe, v, releases+"/download/v"+v+"/"+name, sum, func(done, total int64) { p.report("downloading", done, total) })
	p.stop()
	if err != nil {
		return err
	}
	fmt.Printf("upgraded %s → %s%s\n", version(), v, ui.Aside("restart pxechamp serve; "+exe+".old is the old one until then"))
	return nil
}

func newerRelease(v string) bool { return semver.Compare("v"+v, "v"+release) > 0 }

// program is the file of this program.
func program() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

const newContainer = `docker pull ghcr.io/wubbl0rz/pxechamp
docker rm -f pxechamp
docker run -d --name pxechamp --network host --restart unless-stopped \
  --cap-drop ALL --cap-add NET_BIND_SERVICE \
  -v pxechamp:/var/lib/pxechamp ghcr.io/wubbl0rz/pxechamp`

// installedBy tells what brought the program (package, container, "" = neither), and the command
// that upgrades it.
func installedBy(exe string) (by, command string) {
	for f, tool := range map[string]string{"/.dockerenv": "docker", "/run/.containerenv": "podman"} {
		if _, err := os.Stat(f); err == nil {
			return "container", strings.ReplaceAll(newContainer, "docker", tool)
		}
	}
	for _, p := range [][]string{
		{"dpkg", "-S", "sudo apt update && sudo apt install pxechamp"},
		{"rpm", "-qf", "sudo dnf upgrade --refresh pxechamp"},
	} {
		if exec.Command(p[0], p[1], exe).Run() == nil {
			return "package", p[2]
		}
	}
	return "", ""
}

// newestRelease finds the program of the newest release for this machine in its SHA256SUMS, which
// releaseKey has signed. The version is part of the name, so it is signed, too.
func newestRelease() (version, name, sum string, err error) {
	keys, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(releaseKey))
	if err != nil {
		return "", "", "", errors.New("this build has no release key: download a release\n  " + releases)
	}
	var files [2][]byte
	for i, f := range []string{"SHA256SUMS", "SHA256SUMS.asc"} {
		body, _, err := get(releases + "/latest/download/" + f)
		if err != nil {
			return "", "", "", err
		}
		files[i], err = io.ReadAll(io.LimitReader(body, 1<<20))
		body.Close()
		if err != nil {
			return "", "", "", err
		}
	}
	if _, err := openpgp.CheckArmoredDetachedSignature(keys, bytes.NewReader(files[0]), bytes.NewReader(files[1]), nil); err != nil {
		return "", "", "", fmt.Errorf("the newest release has a wrong signature, nothing changed: %w", err)
	}
	m := regexp.MustCompile(`(?m)^([0-9a-f]{64})  (pxechamp-(\S+)-linux-` + runtime.GOARCH + `)$`).FindSubmatch(files[0])
	if m == nil || !semver.IsValid("v"+string(m[3])) {
		return "", "", "", errors.New("the newest release has no program for " + runtime.GOARCH)
	}
	return string(m[3]), string(m[2]), string(m[1]), nil
}

func get(url string) (io.ReadCloser, int64, error) {
	c := http.Client{Timeout: 30 * time.Minute}
	r, err := c.Get(url)
	if err != nil {
		return nil, 0, err
	}
	if r.StatusCode != http.StatusOK {
		r.Body.Close()
		return nil, 0, fmt.Errorf("%s: %s", url, r.Status)
	}
	return r.Body, r.ContentLength, nil
}

// counter reports how much was written to it.
type counter struct {
	done, total int64
	report      func(done, total int64)
	last        time.Time
}

func (c *counter) Write(b []byte) (int, error) {
	c.done += int64(len(b))
	if time.Since(c.last) > reportEvery {
		c.last = time.Now()
		c.report(c.done, c.total)
	}
	return len(b), nil
}

// replaceProgram puts the program at url in the place of exe when its checksum is right and it
// runs. The old one stays as exe.old until serve has started (ready).
func replaceProgram(exe, version, url, sum string, report func(done, total int64)) error {
	f, err := os.CreateTemp(filepath.Dir(exe), ".pxechamp-*")
	if err != nil {
		return fmt.Errorf("%w\n  sudo pxechamp self-upgrade", err)
	}
	defer os.Remove(f.Name()) // gone when all went well
	defer f.Close()
	body, size, err := get(url)
	if err != nil {
		return err
	}
	defer body.Close()
	h, c := sha256.New(), &counter{total: size, report: report}
	report(0, size)
	if _, err = io.Copy(io.MultiWriter(f, h, c), body); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return errors.New("the download has a wrong checksum, nothing changed: try again")
	}
	if err := errors.Join(f.Chmod(0o755), f.Sync(), f.Close()); err != nil {
		return err
	}
	if out, err := exec.Command(f.Name(), "version").Output(); err != nil || strings.TrimSpace(string(out)) != version {
		return fmt.Errorf("the new program does not run here, nothing changed: %q, %v", out, err)
	}
	os.Remove(exe + ".old")
	if err := os.Link(exe, exe+".old"); err != nil {
		return err
	}
	return os.Rename(f.Name(), exe)
}
