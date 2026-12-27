package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDataOwner(t *testing.T) {
	dir := t.TempDir()
	if _, _, ok := dataOwner(filepath.Join(dir, "none")); ok {
		t.Error("a folder that is not there has an owner")
	}
	if uid, gid, ok := dataOwner(dir); !ok || uid != os.Getuid() || gid != os.Getgid() {
		t.Errorf("owner %d:%d %v, want %d:%d", uid, gid, ok, os.Getuid(), os.Getgid())
	}
}

// Needs root, in this folder: go test -c, then sudo ./server.test -test.run BecomeOwner
func TestBecomeOwner(t *testing.T) {
	if data := os.Getenv("BECOME_OWNER"); data != "" { // the process of its own, below
		if err := becomeOwner(data); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(data, "new"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if os.Getuid() != 0 {
		t.Skip("needs root")
	}
	for _, c := range []struct{ folder, db, want int }{
		{1234, 1234, 1234},
		{1234, 0, 0}, // serve runs as root on the folder of somebody
		{1234, -1, 1234},
		{0, 0, 0},
	} {
		dir := t.TempDir()
		os.Chmod(filepath.Dir(dir), 0o755)
		if c.db >= 0 {
			db := filepath.Join(dir, "pxechamp.db")
			os.WriteFile(db, nil, 0o600)
			os.Chown(db, c.db, c.db)
		}
		os.Chown(dir, c.folder, c.folder)
		cmd := exec.Command(os.Args[0], "-test.run=^TestBecomeOwner$")
		cmd.Env = append(os.Environ(), "BECOME_OWNER="+dir)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%+v: %v\n%s", c, err, out)
		}
		if uid, _, _ := dataOwner(filepath.Join(dir, "new")); uid != c.want {
			t.Errorf("%+v: the new file belongs to %d", c, uid)
		}
	}
}
