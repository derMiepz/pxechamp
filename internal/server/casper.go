package server

import (
	"os"
	"path"
	"strings"
)

// Ubuntu and Linux Mint start with casper. It can load the ISO into RAM only as a whole and into
// half of the RAM, so entries/casper-fetch does that instead, into nearly all of it. cutISO makes
// the ISO smaller before.

// cutISO ends an ISO before the first file of the folder dir ("pool/restricted/l"). The files from
// there on stay in it, but empty: apt then takes such a package from the next source, while it gives
// up on a file that is missing or cannot be read. It returns how many bytes that saved: 0, and the
// ISO stays whole, when there is no such folder, or when files from outside its parent
// ("pool/restricted") come after it.
func cutISO(name, dir string) (int64, error) {
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	root, err := readISOEntry(f, 16*isoSector+156) // in the volume descriptor
	if err != nil {
		return 0, err
	}
	dir = strings.ToUpper(dir)
	cut, end := st.Size(), int64(0) // where dir begins, where the files outside its parent end
	var last []isoEntry             // the files in the parent
	var walk func(d isoEntry, in string) error
	walk = func(d isoEntry, in string) error {
		entries, err := d.list(f)
		if err != nil {
			return err
		}
		for _, e := range entries {
			p, start := in+e.name+"/", int64(e.sector)*isoSector
			switch {
			case e.dir:
				end = max(end, start+int64(e.bytes))
				if err := walk(e, p); err != nil {
					return err
				}
			case e.bytes == 0:
			case strings.HasPrefix(p, path.Dir(dir)+"/"):
				last = append(last, e)
				if strings.HasPrefix(p, dir+"/") {
					cut = min(cut, start)
				}
			default:
				end = max(end, start+int64(e.bytes))
			}
		}
		return nil
	}
	if err := walk(root, ""); err != nil {
		return 0, err
	}
	if cut < end {
		return 0, nil
	}
	for _, e := range last {
		if int64(e.sector)*isoSector >= cut {
			e.sector, e.bytes = 0, 0
			if err := e.write(f); err != nil {
				return 0, err
			}
		}
	}
	return st.Size() - cut, f.Truncate(cut)
}
