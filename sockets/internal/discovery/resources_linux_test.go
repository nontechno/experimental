//go:build linux

package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestProcessInventoriesIgnoreListeningMode(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	link := func(name, target string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
	link("self", "100")
	link("100/ns/net", "net:[100]")
	link("net", "100/net")
	for _, proto := range []string{"tcp", "tcp6", "udp", "udp6", "unix"} {
		write("100/net/"+proto, "header\n")
	}
	write("100/net/tcp", "header\n0: 0100007F:1F90 00000000:0000 0A 0:0 00:0 0 1000 0 42\n1: 0100007F:1F91 0100007F:0050 01 0:0 00:0 0 1000 0 43\n")
	write("100/net/unix", "header\n0: 2 0 00000000 0001 03 44\n")
	write("100/status", "Name:\tresources\nUid:\t1000 1000 1000 1000\n")
	for fd, inode := range map[int]int{3: 42, 4: 43, 5: 44, 6: 45, 11: 43} {
		link(fmt.Sprintf("100/fd/%d", fd), fmt.Sprintf("socket:[%d]", inode))
	}
	for i, flags := range []uint64{unix.O_RDONLY, unix.O_WRONLY | unix.O_APPEND, unix.O_RDWR, unix.O_PATH} {
		fd := 7 + i
		name := fmt.Sprintf("data/file %d", fd)
		write(name, "contents")
		link(fmt.Sprintf("100/fd/%d", fd), filepath.Join(root, name))
		var stat unix.Stat_t
		if err := unix.Stat(filepath.Join(root, name), &stat); err != nil {
			t.Fatal(err)
		}
		write(fmt.Sprintf("100/fdinfo/%d", fd), fmt.Sprintf("pos:\t%d\nflags:\t%o\nmnt_id:\t77\nino:\t%d\n", fd, flags, stat.Ino))
	}
	link("100/cwd", root)
	link("100/root", root)
	link("100/exe", filepath.Join(root, "data/file 7"))
	write("100/maps", "1000-2000 r--p 0 08:01 999 /tmp/mapped file (deleted)\n2000-3000 rw-p 0 08:01 999 /tmp/mapped file (deleted)\n3000-4000 rw-p 0 00:00 0 [heap]\n")
	snapshot, err := Scan(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Sockets) != 1 || snapshot.Sockets[0].State != "LISTEN" {
		t.Fatalf("main default mode changed: %+v", snapshot.Sockets)
	}
	if len(snapshot.Sockets[0].Owners) != 1 {
		t.Fatal("listener owner missing")
	}
	p := snapshot.Sockets[0].Owners[0].Process
	if len(p.Sockets) != 4 || p.FDCount != 9 {
		t.Fatalf("missing app sockets or FD count: %+v", p)
	}
	states := map[string]bool{}
	for _, held := range p.Sockets {
		states[held.Socket.State] = true
		if len(held.Socket.Owners) != 0 {
			t.Fatal("app socket metadata recursively retains process owners")
		}
		if held.Socket.Inode == 43 && fmt.Sprint(held.FDs) != "[4 11]" {
			t.Fatal("shared socket FDs not grouped")
		}
		if held.Socket.Inode == 45 && held.Resolved {
			t.Fatal("unsupported socket was falsely resolved")
		}
	}
	for _, state := range []string{"LISTEN", "ESTABLISHED", "CONNECTED", "unavailable"} {
		if !states[state] {
			t.Fatalf("missing state %s", state)
		}
	}
	access := map[int]string{}
	mapped := false
	references := 0
	for _, file := range p.Files {
		if file.FD != nil {
			access[*file.FD] = file.Access
			if file.Position == nil || *file.Position != int64(*file.FD) || file.MountID != "77" || file.Size == nil || *file.Size != 8 {
				t.Fatalf("missing file attributes: %+v", file)
			}
		} else if file.Source == "mmap" {
			mapped = true
			if file.Path != "/tmp/mapped file (deleted)" || file.Regions != 2 || file.Access != "read/write" || !file.Deleted || !strings.Contains(file.Mode, "rw-p") {
				t.Fatalf("mapped file incorrect: %+v", file)
			}
		} else {
			references++
		}
	}
	for fd, want := range map[int]string{7: "read", 8: "write", 9: "read/write", 10: "path only"} {
		if access[fd] != want {
			t.Errorf("FD %d access %q, want %q", fd, access[fd], want)
		}
	}
	if !mapped || references != 3 {
		t.Fatalf("mapped files or cwd/root/exe references missing: %+v", p.Files)
	}
	if _, err := json.Marshal(snapshot); err != nil {
		t.Fatalf("resource inventory cannot be exported: %v", err)
	}
}

func TestUnavailableFileAccessStaysUnknown(t *testing.T) {
	file := ProcessFile{Access: "unknown"}
	readFDInfo(filepath.Join(t.TempDir(), "missing"), &file)
	if file.Access != "unknown" || len(file.Errors) == 0 {
		t.Fatal("missing FD metadata must not be reported as read-only")
	}
}
