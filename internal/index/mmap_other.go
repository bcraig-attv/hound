//go:build !unix

package index

import (
	"os"

	"github.com/kellegous/poop"
)

type mappedFile struct {
	data []byte
}

func openMappedFile(path string) (*mappedFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, poop.Chain(err)
	}
	return &mappedFile{data: data}, nil
}

func (m *mappedFile) Close() error {
	return nil
}
