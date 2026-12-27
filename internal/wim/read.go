package wim

import (
	"bytes"
	"cmp"
	"crypto/sha1"
	"fmt"
	"io"
	"runtime"
	"slices"
)

// workers is how many chunks are unpacked at the same time. Each one takes up to 64 MiB,
// plus its packed data.
var workers = min(runtime.NumCPU(), 4)

type chunkKey struct {
	res *resource
	i   int64
}

type chunkData struct {
	buf  *buffers
	data []byte
	err  error
}

// read calls fn for each blob, in the order of the file, so that no chunk is unpacked twice.
// fn has to read all of it; then the SHA-1 is compared.
func (w *WIM) read(blobs []blob, fn func(blob, io.Reader) error) error {
	blobs = slices.Clone(blobs)
	slices.SortFunc(blobs, func(a, b blob) int {
		return cmp.Or(cmp.Compare(a.res.offset, b.res.offset), cmp.Compare(a.offset, b.offset))
	})
	var keys []chunkKey
	for _, b := range blobs {
		if err := w.readChunks(b.res); err != nil {
			return err
		}
		for i := b.offset / b.res.chunk; b.size > 0 && i*b.res.chunk < b.offset+b.size; i++ {
			if k := (chunkKey{b.res, i}); len(keys) == 0 || keys[len(keys)-1] != k {
				keys = append(keys, k)
			}
		}
	}

	// The workers unpack ahead; the results come in order. bufs limits the memory.
	bufs := make(chan *buffers, workers)
	for range workers {
		bufs <- &buffers{}
	}
	results := make(chan chan chunkData, workers)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		defer close(results)
		for _, k := range keys {
			var buf *buffers
			select {
			case buf = <-bufs:
			case <-stop:
				return
			}
			result := make(chan chunkData, 1)
			results <- result // has room: there are not more results than buffers
			go func() {
				data, err := w.readChunk(k.res, k.i, buf)
				result <- chunkData{buf, data, err}
			}()
		}
	}()

	var key chunkKey
	var chunk chunkData
	next := 0
	load := func(k chunkKey) ([]byte, error) {
		if k != key {
			if next > 0 {
				bufs <- chunk.buf
			}
			key, chunk = keys[next], <-<-results
			next++
		}
		return chunk.data, chunk.err
	}
	var done, total int64
	for _, b := range blobs {
		total += b.size
	}
	for _, b := range blobs {
		if w.Progress != nil {
			if err := w.Progress(done, total); err != nil {
				return err
			}
		}
		done += b.size
		h := sha1.New()
		r := &blobReader{blob: b, load: load}
		if err := fn(b, io.TeeReader(r, h)); err != nil {
			return err
		}
		if r.done != b.size || hash(h.Sum(nil)) != b.hash {
			return fmt.Errorf("damaged WIM file: wrong SHA-1 of file %x", b.hash)
		}
	}
	return nil
}

// blobReader reads a blob out of its chunks.
type blobReader struct {
	blob
	done int64
	load func(chunkKey) ([]byte, error)
}

func (r *blobReader) Read(p []byte) (int, error) {
	if r.done == r.size {
		return 0, io.EOF
	}
	at := r.offset + r.done
	data, err := r.load(chunkKey{r.res, at / r.res.chunk})
	if err != nil {
		return 0, err
	}
	n := copy(p[:min(int64(len(p)), r.size-r.done)], data[at%r.res.chunk:])
	r.done += int64(n)
	return n, nil
}

// readMetadata returns the unpacked metadata of an image.
func (w *WIM) readMetadata(image int) ([]byte, error) {
	if image < 1 || image > len(w.Images) {
		return nil, fmt.Errorf("the WIM file has no image %d", image)
	}
	m := w.Images[image-1].metadata
	if m.size > maxTable {
		return nil, damaged("size of the metadata")
	}
	var b bytes.Buffer
	err := w.read([]blob{m}, func(_ blob, r io.Reader) error {
		_, err := b.ReadFrom(r)
		return err
	})
	return b.Bytes(), err
}
