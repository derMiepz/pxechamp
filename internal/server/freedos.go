package server

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/wubbl0rz/pxechamp/internal/isofs"
	"github.com/wubbl0rz/pxechamp/internal/ui"
)

// FreeDOS gets the files of DATA/custom/freedos as a hard disk of its own, before those of the machine: a FAT file system
// that is made while iPXE reads it. iPXE can not write to it. So the first script of FreeDOS on its CD is replaced while the
// CD is sent, by one that copies the files into a RAM drive. Without files nothing of this happens.

const (
	dosLimit    = 100 << 20 // of all files: the RAM drive has 128 MB in QEMU
	dosMaxFiles = 500       // the root folder has 512 places
	dosKept     = 3         // that many states of the folder can still be read by the machines that started with them
)

// unpacks tells that a file is an archive that the page unpacks. DOS can not, and does not get it.
var dosArchive = regexp.MustCompile(`(?i)\.(zip|tar|tar\.gz|tgz)$`)

func (b *toolBox) unpacks(name string) bool { return b.dos && dosArchive.MatchString(name) }

// left is how large a new file may be.
func (b *toolBox) left(name string, files []shellFile) int64 {
	if !b.dos {
		return math.MaxInt64
	}
	left := int64(dosLimit)
	for _, f := range files {
		if f.Problem == "" && !b.unpacks(f.Name) && !b.unpacks(name) {
			left -= f.Size
		}
	}
	return left
}

func (b *toolBox) tooMuch(size, left int64) string {
	return fmt.Sprintf("%s gets at most %s together. This has %s, %s are left", b.who, ui.Bytes(dosLimit), ui.Bytes(size), ui.Bytes(left))
}

// dosFiles sets the names that the files have in DOS, and what is too much for it.
func dosFiles(files []shellFile) {
	seen, n, left := map[string]bool{}, 0, int64(dosLimit)
	for i := range files {
		f := &files[i]
		if f.Problem != "" || dosArchive.MatchString(f.Name) {
			continue
		}
		if n++; f.Size > left || n > dosMaxFiles {
			f.Problem = fmt.Sprintf("DOS gets at most %s and %d files", ui.Bytes(dosLimit), dosMaxFiles)
			continue
		}
		left -= f.Size
		if name := dosName(f.Name, seen); name != strings.ToUpper(f.Name) {
			f.DOS = name
		}
	}
}

// dosName makes a name of 8 and 3 characters that is not in seen, as Windows does: BIOS-U~1.ROM.
func dosName(name string, seen map[string]bool) string {
	clean := func(s string, n int) string {
		s = strings.NewReplacer(".", "", "+", "").Replace(strings.ToUpper(s))
		return s[:min(len(s), n)]
	}
	ext := path.Ext(name)
	base, ext := clean(strings.TrimSuffix(name, ext), 100), clean(ext, 3)
	join := func(base string) string { return strings.TrimSuffix(base+"."+ext, ".") }
	short := join(base)
	for i := 1; len(base) > 8 && i == 1 || seen[short]; i++ {
		tail := fmt.Sprintf("~%d", i)
		short = join(base[:min(len(base), 8-len(tail))] + tail)
	}
	seen[short] = true
	return short
}

// layer is a part of a file that is put together while it is read.
type layer struct {
	at, size int64
	r        io.ReaderAt
}

func bytesAt(at int64, b []byte) layer { return layer{at, int64(len(b)), bytes.NewReader(b)} }

// layers lie over each other, the last one on top. Between them are zeros.
type layers []layer

func (l layers) Size() (size int64) {
	for _, p := range l {
		size = max(size, p.at+p.size)
	}
	return size
}

func (l layers) ReadAt(b []byte, off int64) (int, error) {
	n := max(0, min(int64(len(b)), l.Size()-off))
	clear(b[:n])
	for _, p := range l {
		from, to := max(off, p.at), min(off+n, p.at+p.size)
		if from >= to {
			continue
		}
		if m, err := p.r.ReadAt(b[from-off:to-off], from-p.at); int64(m) < to-from {
			return 0, cmp.Or(err, io.ErrUnexpectedEOF)
		}
	}
	if n < int64(len(b)) {
		return int(n), io.EOF
	}
	return int(n), nil
}

// dosBoot is what a machine starts: the disk with the files, and the CD. The garbage collector closes the files, once no
// machine can ask for it any more.
type dosBoot struct {
	stamp     string
	disk, iso layers
}

// boot returns it for the files that are there now, nil when there are none.
func (b *toolBox) boot() (*dosBoot, error) {
	files, err := b.files()
	if err != nil {
		return nil, err
	}
	files = slices.DeleteFunc(files, func(f shellFile) bool { return f.Problem != "" || b.unpacks(f.Name) })
	if len(files) == 0 {
		return nil, nil
	}
	iso, err := os.Open(filepath.Join(b.app.about.Data, "entries", "freedos", "current", "freedos.iso"))
	if err != nil {
		return nil, err
	}
	st, err := iso.Stat()
	if err != nil {
		return nil, err
	}
	stamp := fmt.Appendf(nil, "%s %d %d\n", version(), st.Size(), st.ModTime().UnixNano())
	disk := make([]*os.File, len(files))
	for i, f := range files {
		if disk[i], err = os.Open(filepath.Join(b.dir(), f.Name)); err != nil {
			return nil, err
		}
		st, err := disk[i].Stat()
		if err != nil {
			return nil, err
		}
		if st.Size() != f.Size {
			return nil, errors.New(f.Name + " is changing")
		}
		stamp = fmt.Appendf(stamp, "%s %d %d\n", f.Name, f.Size, st.ModTime().UnixNano())
	}
	boot := &dosBoot{stamp: fmt.Sprintf("%08x", crc32.ChecksumIEEE(stamp))}
	if i := slices.IndexFunc(b.boots, func(o *dosBoot) bool { return o.stamp == boot.stamp }); i >= 0 {
		return b.boots[i], nil
	}
	if boot.disk, err = dosDisk(files, disk); err != nil {
		return nil, err
	}
	cd := layer{0, st.Size(), iso}
	if boot.iso, err = dosCD(iso, cd, dosNameOf(files[len(files)-1])); err != nil {
		slog.Error("freedos: it starts as it is, with the files on a drive that is read only", "err", err)
		boot.iso = layers{cd}
	}
	b.boots = append(b.boots[max(0, len(b.boots)-dosKept+1):], boot)
	return boot, nil
}

func dosNameOf(f shellFile) string { return cmp.Or(f.DOS, strings.ToUpper(f.Name)) }

// handleDOS is the part of the start of FreeDOS with files: none, and it starts as it is.
func (app *webApp) handleDOS(w http.ResponseWriter, r *http.Request) {
	io.WriteString(w, "#!ipxe\n")
	app.dos.mu.Lock()
	defer app.dos.mu.Unlock()
	boot, err := app.dos.boot()
	if boot == nil && err == nil {
		return
	}
	if err != nil {
		slog.Error("freedos", "err", err)
	} else {
		at := app.net.Load().base + "/custom/freedos/" + boot.stamp
		fmt.Fprintf(w, "sanhook --drive 0x80 %s.img && sanboot --drive 0xe0 %s.iso ||\nsanunhook --drive 0x80 ||\n", at, at)
	}
	io.WriteString(w, "prompt --timeout 10000 Your files did not load, press any key to go on without them ||\n")
}

// handleDOSFile serves the disk and the CD of a dosBoot.
func (app *webApp) handleDOSFile(w http.ResponseWriter, r *http.Request) {
	stamp, ext, _ := strings.Cut(r.PathValue("file"), ".")
	app.dos.mu.Lock()
	find := func() int { return slices.IndexFunc(app.dos.boots, func(b *dosBoot) bool { return b.stamp == stamp }) }
	i := find()
	if i < 0 { // PXEChamp was started again
		app.dos.boot()
		i = find()
	}
	var file layers
	name := map[string]string{"img": "files.img", "iso": "freedos.iso"}[ext]
	if i >= 0 {
		file = map[string]layers{"img": app.dos.boots[i].disk, "iso": app.dos.boots[i].iso}[ext]
	}
	app.dos.mu.Unlock()
	if file == nil {
		http.NotFound(w, r)
		return
	}
	app.sendFile(w, r, oneFile{file}, name, "custom/freedos/"+name)
}

// oneFile is a file system that has only this one, under any name.
type oneFile struct{ layers }

func (f oneFile) Open(name string) (fs.File, error) { return isofs.File(name, f.layers), nil }

// dosDisk returns a hard disk with one partition, FAT16, that has the files. All of it but the files is in the first layer.
func dosDisk(list []shellFile, files []*os.File) (layers, error) {
	const (
		sector, perCluster, start = 512, 4, 63 // start: of the partition
		cluster                   = perCluster * sector
		rootEntries               = 512
	)
	clusters := 0
	for _, f := range list {
		clusters += int((f.Size + cluster - 1) / cluster)
	}
	total := max(clusters, 4200) // fewer would be FAT12
	perFAT := (total+2)*2/sector + 1
	data := 1 + 2*perFAT + rootEntries*32/sector // the first sector of the clusters
	sectors := data + total*perCluster
	cylinders := (start+sectors)/(255*63) + 1

	head := make([]byte, (start+data)*sector)
	p := head[446:]
	p[1], p[4], p[5], p[6], p[7] = 1, 0x0e, 254, 63, byte(cylinders-1) // 0x0e: FAT16, LBA. At most 13 cylinders
	le.PutUint32(p[8:], start)
	le.PutUint32(p[12:], uint32(sectors))
	copy(head[510:], "\x55\xaa")
	v := head[start*sector:]
	copy(v, "\xeb\x3c\x90MSWIN4.1")
	le.PutUint16(v[11:], sector)
	v[13] = perCluster
	le.PutUint16(v[14:], 1) // the FATs begin after this sector
	v[16] = 2
	le.PutUint16(v[17:], rootEntries)
	if sectors < 1<<16 {
		le.PutUint16(v[19:], uint16(sectors))
	} else {
		le.PutUint32(v[32:], uint32(sectors))
	}
	v[21] = 0xf8 // a hard disk
	le.PutUint16(v[22:], uint16(perFAT))
	le.PutUint16(v[24:], 63)
	le.PutUint16(v[26:], 255)
	le.PutUint32(v[28:], start)
	v[36], v[38] = 0x80, 0x29
	copy(v[39:], "PXECPXECHAMP   FAT16   ")
	copy(v[510:], "\x55\xaa")
	fat, root := v[sector:], v[(1+2*perFAT)*sector:]
	le.PutUint32(fat, 0xfffffff8)
	copy(root, "PXECHAMP   \x08")

	disk, next := layers{{}}, 2
	for i, f := range list {
		st, err := files[i].Stat()
		if err != nil {
			return nil, err
		}
		base, ext, _ := strings.Cut(dosNameOf(f), ".")
		e, t := root[32*(i+1):], st.ModTime()
		copy(e, fmt.Sprintf("%-8s%-3s ", base, ext)) // the space is the attribute of a file
		le.PutUint16(e[22:], uint16(t.Hour()<<11|t.Minute()<<5|t.Second()/2))
		le.PutUint16(e[24:], uint16(max(0, t.Year()-1980)<<9|int(t.Month())<<5|t.Day()))
		le.PutUint32(e[28:], uint32(f.Size))
		if f.Size == 0 {
			continue
		}
		le.PutUint16(e[26:], uint16(next))
		disk = append(disk, layer{int64(start+data+(next-2)*perCluster) * sector, f.Size, files[i]})
		for n := (f.Size + cluster - 1) / cluster; n > 1; n-- {
			le.PutUint16(fat[2*next:], uint16(next+1))
			next++
		}
		le.PutUint16(fat[2*next:], 0xffff)
		next++
	}
	copy(fat[perFAT*sector:], fat[:perFAT*sector])
	disk[0] = bytesAt(0, head)
	return append(disk, bytesAt(int64(cylinders)*255*63*sector-1, []byte{0})), nil
}

// dosScript is the first thing that FreeDOS runs, from its floppy A:. LAST is the last file: xcopy goes by the order.
const dosScript = `@echo off
set DOSDIR=A:\FREEDOS
set PATH=A:\;A:\FREEDOS\BIN
set FDRAMDRV=
for %%s in ( 256M 128M 64M 32M 16M ) do if "%FDRAMDRV%" == "" call FDRAMDRV %%s 32
if "%FDRAMDRV%" == "" call FDRAMDRV LAST CHANCE
cls
if "%FDRAMDRV%" == "" goto readonly
xcopy /E /Y C:\*.* %FDRAMDRV%\ >NUL
if errorlevel 1 goto readonly
if not exist %FDRAMDRV%\LAST goto readonly
set TEMP=%FDRAMDRV%\
set TMP=%FDRAMDRV%\
%FDRAMDRV%
dir /w
echo Your files, in the RAM: a restart deletes what you write here.
goto done
:readonly
C:
dir /w
echo Your files, read only: they do not fit into the RAM.
:done
`

// dosCD returns the CD with dosScript in place of FDAUTO.BAT on the floppy that it starts, and without the 50 seconds that
// its menu waits. Size and place of the files are read, not known.
func dosCD(iso *os.File, cd layer, last string) (layers, error) {
	root, err := readISOEntry(iso, 16*isoSector+156)
	if err != nil {
		return nil, err
	}
	dir, err := root.find(iso, "ISOLINUX")
	if err != nil {
		return nil, err
	}
	conf, err := dir.find(iso, "ISOLINUX.CFG")
	if err != nil {
		return nil, err
	}
	menu := make([]byte, min(conf.bytes, 64<<10))
	if _, err := iso.ReadAt(menu, int64(conf.sector)*isoSector); err != nil {
		return nil, err
	}
	menu = bytes.Replace(menu, []byte("TIMEOUT 500"), []byte("TIMEOUT 1  "), 1)
	e, err := dir.find(iso, "FDLIVE.IMG")
	if err != nil {
		return nil, err
	}
	floppy := make([]byte, min(int64(e.bytes), 1440<<10))
	at := int64(e.sector) * isoSector
	if _, err := iso.ReadAt(floppy, at); err != nil {
		return nil, err
	}
	script := []byte(strings.ReplaceAll(strings.Replace(dosScript, "LAST go", last+" go", 1), "\n", "\r\n"))
	unknown := errors.New("its floppy is not as expected")
	if len(floppy) < 1440<<10 || le.Uint16(floppy[11:]) != 512 {
		return nil, unknown
	}
	cluster, fat := int(floppy[13])*512, int(le.Uint16(floppy[14:]))*512
	files := fat + int(floppy[16])*int(le.Uint16(floppy[22:]))*512
	data := files + int(le.Uint16(floppy[17:]))*32
	if cluster == 0 || data > len(floppy) {
		return nil, unknown
	}
	for i := files; i < data; i += 32 {
		if string(floppy[i:i+11]) != "FDAUTO  BAT" {
			continue
		}
		first := int(le.Uint16(floppy[i+26:]))
		for n := first; n < first+(len(script)-1)/cluster; n++ { // its clusters follow each other
			next := le.Uint16(floppy[fat+n+n/2:])
			if n&1 == 1 {
				next >>= 4
			}
			if int(next&0xfff) != n+1 {
				return nil, unknown
			}
		}
		return layers{cd, bytesAt(int64(conf.sector)*isoSector, menu), bytesAt(at+int64(data+(first-2)*cluster), script), bytesAt(at+int64(i)+28, le.AppendUint32(nil, uint32(len(script))))}, nil
	}
	return nil, unknown
}
