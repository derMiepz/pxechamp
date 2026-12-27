package server

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// dataOwner is who the data belongs to: the owner of the database, or of the folder when there is
// none yet. ok = false: there is no folder.
func dataOwner(data string) (uid, gid int, ok bool) {
	fi, err := os.Stat(filepath.Join(data, "pxechamp.db"))
	if err != nil {
		fi, err = os.Stat(data)
	}
	if err != nil {
		return 0, 0, false
	}
	st := fi.Sys().(*syscall.Stat_t)
	return int(st.Uid), int(st.Gid), true
}

// becomeOwner gives up root for the owner of the data, so that a service without root can still
// change every file after "sudo pxechamp update".
func becomeOwner(data string) error {
	uid, gid, ok := dataOwner(data)
	if os.Geteuid() != 0 || !ok || uid == 0 {
		return nil
	}
	if err := cmp.Or(syscall.Setgroups([]int{gid}), syscall.Setgid(gid), syscall.Setuid(uid)); err != nil {
		return fmt.Errorf("%s belongs to user %d: %w", data, uid, err)
	}
	return nil
}
