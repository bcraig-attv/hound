package index

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/kellegous/poop"
)

const (
	rawDataFilename = "raw.dat"
	rawIdxFilename  = "raw.idx"
	rawIdxEntrySize = 12
)

type rawPackWriter struct {
	dat    *os.File
	datBuf *bufio.Writer
	idx    *os.File
	idxBuf *bufio.Writer
	offset int64
}

func createRawPack(dir string) (*rawPackWriter, error) {
	dat, err := os.Create(filepath.Join(dir, rawDataFilename))
	if err != nil {
		return nil, poop.Chain(err)
	}
	idx, err := os.Create(filepath.Join(dir, rawIdxFilename))
	if err != nil {
		_ = dat.Close()
		return nil, poop.Chain(err)
	}
	return &rawPackWriter{
		dat:    dat,
		datBuf: bufio.NewWriterSize(dat, 64<<10),
		idx:    idx,
		idxBuf: bufio.NewWriterSize(idx, 16<<10),
	}, nil
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func (w *rawPackWriter) writer() (*countingWriter, int64) {
	return &countingWriter{w: w.datBuf}, w.offset
}

func (w *rawPackWriter) commit(startOff, written int64) error {
	var rec [rawIdxEntrySize]byte
	binary.BigEndian.PutUint64(rec[0:8], uint64(startOff))
	binary.BigEndian.PutUint32(rec[8:12], uint32(written))
	if _, err := w.idxBuf.Write(rec[:]); err != nil {
		return poop.Chain(err)
	}
	w.offset = startOff + written
	return nil
}

func (w *rawPackWriter) abort(startOff int64) error {
	// Flush prior committed files buffered before startOff, then truncate the rejected bytes.
	if err := w.datBuf.Flush(); err != nil {
		return poop.Chain(err)
	}
	if _, err := w.dat.Seek(startOff, io.SeekStart); err != nil {
		return poop.Chain(err)
	}
	return poop.Chain(w.dat.Truncate(startOff))
}

func (w *rawPackWriter) Close() error {
	flushDat := w.datBuf.Flush()
	flushIdx := w.idxBuf.Flush()
	closeDat := w.dat.Close()
	closeIdx := w.idx.Close()
	for _, err := range []error{flushDat, flushIdx, closeDat, closeIdx} {
		if err != nil {
			return poop.Chain(err)
		}
	}
	return nil
}

type rawPackReader struct {
	dat *mappedFile
	idx *mappedFile
}

func openRawPack(dir string) (*rawPackReader, error) {
	dat, err := openMappedFile(filepath.Join(dir, rawDataFilename))
	if err != nil {
		return nil, poop.Chain(err)
	}
	idx, err := openMappedFile(filepath.Join(dir, rawIdxFilename))
	if err != nil {
		_ = dat.Close()
		return nil, poop.Chain(err)
	}
	return &rawPackReader{dat: dat, idx: idx}, nil
}

func (r *rawPackReader) slice(fileID uint32) ([]byte, error) {
	pos := int(fileID) * rawIdxEntrySize
	if pos < 0 || pos+rawIdxEntrySize > len(r.idx.data) {
		return nil, os.ErrNotExist
	}
	off := binary.BigEndian.Uint64(r.idx.data[pos : pos+8])
	length := binary.BigEndian.Uint32(r.idx.data[pos+8 : pos+12])
	end := off + uint64(length)
	if end < off || end > uint64(len(r.dat.data)) {
		return nil, errors.New("corrupt raw packfile offset")
	}
	return r.dat.data[off:end], nil
}

func (r *rawPackReader) Close() error {
	if r == nil {
		return nil
	}
	errDat := r.dat.Close()
	errIdx := r.idx.Close()
	if errDat != nil {
		return poop.Chain(errDat)
	}
	return poop.Chain(errIdx)
}
