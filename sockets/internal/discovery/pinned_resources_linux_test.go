//go:build linux

package discovery

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func descriptorFixture(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	base := filepath.Join(root, "42")
	for _, dir := range []string{"fd", "fdinfo"} {
		if err := os.MkdirAll(filepath.Join(base, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	oldPath, newPath := filepath.Join(root, "old"), filepath.Join(root, "new")
	if err := os.WriteFile(oldPath, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("new contents"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(newPath, filepath.Join(base, "fd/7")); err != nil {
		t.Fatal(err)
	}
	return base, oldPath, newPath
}
func TestFDReuseUsesOnlyPinnedTargetMetadata(t *testing.T) {
	base, oldPath, newPath := descriptorFixture(t)
	var stat unix.Stat_t
	if err := unix.Stat(newPath, &stat); err != nil {
		t.Fatal(err)
	}
	info := fmt.Sprintf("pos: 2\nflags: 0100002\nmnt_id: 1\nino: %d\n", stat.Ino)
	if err := os.WriteFile(filepath.Join(base, "fdinfo/7"), []byte(info), 0600); err != nil {
		t.Fatal(err)
	}
	row := readDescriptor(base, fdRecord{fd: 7, target: oldPath})
	if row.Path != newPath || row.Size == nil || *row.Size != 12 || row.Inode != stat.Ino || row.Access != "read/write" || len(row.Errors) == 0 {
		t.Fatalf("mixed or unmarked metadata: %+v", row)
	}
}
func TestFDInfoFromDifferentInodeIsNotAccepted(t *testing.T) {
	base, _, newPath := descriptorFixture(t)
	if err := os.WriteFile(filepath.Join(base, "fdinfo/7"), []byte("pos: 99\nflags: 0100001\nmnt_id: 1\nino: 0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	row := readDescriptor(base, fdRecord{fd: 7, target: newPath})
	if row.Path != newPath || row.Access != "unknown" || row.Flags != "" || row.Position != nil || !strings.Contains(strings.Join(row.Errors, " "), "could not be verified") {
		t.Fatalf("racy FD info accepted: %+v", row)
	}
}
func TestReferenceUsesPinnedPath(t *testing.T) {
	base, oldPath, newPath := descriptorFixture(t)
	if err := os.Symlink(newPath, filepath.Join(base, "exe")); err != nil {
		t.Fatal(err)
	}
	row := readReference(base, "exe", oldPath)
	if row.Path != newPath || row.Size == nil || *row.Size != 12 || len(row.Errors) == 0 {
		t.Fatalf("reference mixed old path and new metadata: %+v", row)
	}
}

func TestParentCacheSeparatesReusedPIDDirectories(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "42")
	write := func(name string) {
		t.Helper()
		if err := os.MkdirAll(base, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, "status"), []byte("Name:\t"+name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("old-parent")
	cache := map[string]*ParentProcess{}
	first := readPinnedParent(root, 42, map[string]string{}, cache)
	if err := os.Rename(base, base+"-old"); err != nil {
		t.Fatal(err)
	}
	write("new-parent")
	second := readPinnedParent(root, 42, map[string]string{}, cache)
	if first.Name != "old-parent" || second.Name != "new-parent" || first == second {
		t.Fatal("parent cache reused a different PID generation")
	}
}
