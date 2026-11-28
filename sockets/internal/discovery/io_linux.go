//go:build linux

package discovery

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

const metadataLimit = 8 << 20
const directoryLimit = 262144

var errMetadataLimit = errors.New("metadata resource limit exceeded")

// These calls run only inside the deadline-controlled scan worker. Size caps
// additionally protect against unexpectedly large proc records or fixtures.
func readMetadata(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, metadataLimit+1))
	if len(data) > metadataLimit {
		return nil, fmt.Errorf("%s: %w (%d bytes)", path, errMetadataLimit, metadataLimit)
	}
	return data, err
}
func readDirectory(path string) ([]os.DirEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(directoryLimit + 1)
	if len(entries) > directoryLimit {
		return nil, fmt.Errorf("%s: %w (%d entries)", path, errMetadataLimit, directoryLimit)
	}
	if err == io.EOF {
		err = nil
	}
	return entries, err
}
