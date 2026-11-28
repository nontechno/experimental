//go:build linux

package discovery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestScanDeadlineIncludesBlockedFilesystemOpen(t *testing.T) {
	proc := t.TempDir()
	for _, dir := range []string{"self", "net"} {
		if err := os.Mkdir(filepath.Join(proc, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.Mkfifo(filepath.Join(proc, "net/tcp"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := Scan(ctx, proc, false)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > time.Second {
		t.Fatalf("blocked open escaped scan deadline: %v", err)
	}
}
func TestMetadataReadBudget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(metadataLimit + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := readMetadata(path); !errors.Is(err, errMetadataLimit) {
		t.Fatal(err)
	}
}
