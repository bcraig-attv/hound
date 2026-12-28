//go:build unix

package index

import (
	"os"
	"syscall"

	"github.com/kellegous/poop"
)

type mappedFile struct {
	f    *os.File
	data []byte
}

func openMappedFile(path string) (*mappedFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, poop.Chain(err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, poop.Chain(err)
	}
	size := st.Size()
	if size == 0 {
		return &mappedFile{f: f}, nil
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, int(size), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		_ = f.Close()
		return nil, poop.Chain(err)
	}
	return &mappedFile{f: f, data: data}, nil
}

func (m *mappedFile) Close() error {
	if m == nil {
		return nil
	}
	var munmapErr error
	if len(m.data) > 0 {
		munmapErr = syscall.Munmap(m.data)
		m.data = nil
	}
	closeErr := m.f.Close()
	if munmapErr != nil {
		return poop.Chain(munmapErr)
	}
	return poop.Chain(closeErr)
}
