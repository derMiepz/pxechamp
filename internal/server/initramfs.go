package server

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"
	"github.com/pierrec/lz4/v4"
	"github.com/ulikunitz/xz"
	"github.com/ulikunitz/xz/lzma"
)

// maxInitramfs is how much of an initramfs is unpacked to look into it.
const maxInitramfs = 3 << 30

// initramfsFiles returns the names of the files in an initramfs, and as names, too, the modules that are
// built into its kernel. It is one or more archives after another, the last one mostly compressed.
func initramfsFiles(r io.Reader) ([]string, error) {
	left := &io.LimitedReader{R: r, N: maxInitramfs}
	names, err := cpioNames(bufio.NewReaderSize(left, 1<<20), nil, 0)
	if err == nil && left.N <= 0 {
		err = errors.New("too large")
	}
	return names, err
}

func cpioNames(r *bufio.Reader, names []string, depth int) ([]string, error) {
	for {
		b, err := r.Peek(1)
		if err == io.EOF {
			return names, nil
		}
		if err != nil {
			return names, err
		}
		if b[0] == 0 { // between two archives
			r.Discard(1)
			continue
		}
		if b, _ := r.Peek(6); string(b) == "070701" || string(b) == "070702" {
			if names, err = readCpio(r, names); err != nil {
				return names, err
			}
			continue
		}
		if depth > 1 {
			return names, errors.New("packed more than once")
		}
		z, err := unpacker(r)
		if err != nil {
			return names, err
		}
		n := len(names)
		names, err = cpioNames(bufio.NewReaderSize(&io.LimitedReader{R: z, N: maxInitramfs}, 1<<20), names, depth+1)
		if c, ok := z.(interface{ Close() }); ok {
			c.Close()
		}
		if err != nil {
			return names, err
		}
		if _, ok := z.(*gzip.Reader); !ok || len(names) == n { // the others read ahead: what follows is lost
			return names, nil
		}
	}
}

// unpacker knows the compressions of the kernel but LZO.
func unpacker(r *bufio.Reader) (io.Reader, error) {
	b, _ := r.Peek(17)
	// the dictionary is memory that the file asks for: 64 MB is what the strongest setting of xz takes
	if bytes.HasPrefix(b, []byte{0x5d, 0, 0}) && le.Uint32(b[1:]) > 64<<20 || bytes.HasPrefix(b, []byte("\xfd7zXZ\x00")) && len(b) == 17 && b[14] == 0x21 && b[16] > 28 {
		return nil, errors.New("it needs too much memory to unpack")
	}
	b = b[:min(len(b), 6)]
	switch {
	case bytes.HasPrefix(b, []byte{0x1f, 0x8b}):
		z, err := gzip.NewReader(r)
		if err == nil {
			z.Multistream(false)
		}
		return z, err
	case bytes.HasPrefix(b, []byte{0x28, 0xb5, 0x2f, 0xfd}):
		return zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(128<<20))
	case bytes.HasPrefix(b, []byte("\xfd7zXZ\x00")):
		return xz.NewReader(r)
	case bytes.HasPrefix(b, []byte("BZh")):
		return bzip2.NewReader(r), nil
	case bytes.HasPrefix(b, []byte{0x02, 0x21, 0x4c, 0x18}):
		return lz4.NewReader(r), nil
	case bytes.HasPrefix(b, []byte{0x5d, 0, 0}):
		return lzma.NewReader(r)
	}
	return nil, fmt.Errorf("packed in an unknown way (% x)", b)
}

// readCpio reads one archive, up to its trailer.
func readCpio(r *bufio.Reader, names []string) ([]string, error) {
	h := make([]byte, 110)
	for {
		if _, err := io.ReadFull(r, h); err != nil {
			return names, err
		}
		if !bytes.HasPrefix(h, []byte("07070")) {
			return names, errors.New("a broken archive")
		}
		size, err := strconv.ParseUint(string(h[54:62]), 16, 32)
		long, err2 := strconv.ParseUint(string(h[94:102]), 16, 32)
		if err := cmp.Or(err, err2); err != nil || long == 0 || long > 4096 {
			return names, errors.New("a broken archive")
		}
		name := make([]byte, long+(-(110+long)&3))
		if _, err := io.ReadFull(r, name); err != nil {
			return names, err
		}
		file := strings.Trim(string(name[:long-1]), "./")
		if file == "TRAILER!!!" {
			return names, nil
		}
		if len(names) > 100_000 {
			return names, errors.New("too many files")
		}
		names = append(names, file)
		skip := int64(size + -size&3)
		if strings.HasSuffix(file, "/modules.builtin") && size < 1<<20 {
			b := make([]byte, size)
			if _, err := io.ReadFull(r, b); err != nil {
				return names, err
			}
			names, skip = append(names, strings.Fields(string(b))...), skip-int64(size)
		}
		if _, err := io.CopyN(io.Discard, r, skip); err != nil {
			return names, err
		}
	}
}
