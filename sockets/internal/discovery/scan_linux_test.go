//go:build linux

package discovery

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestInetAddress(t *testing.T) {
	if binary.NativeEndian.Uint32([]byte{1, 0, 0, 0}) != 1 {
		t.Skip("fixtures use little-endian proc records")
	}
	for input, want := range map[string]string{"0100007F:1F90": "127.0.0.1:8080", "00000000000000000000000001000000:0016": "[::1]:22", "00000000:0000": "0.0.0.0:0"} {
		got, err := inetAddress(input)
		if err != nil || got != want {
			t.Fatalf("%s: got %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"invalid", "01:0010", "0100007F:FFFFF", "0100007F:GGGG"} {
		if _, err := inetAddress(input); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}

func TestInetStates(t *testing.T) {
	line := "0: 0100007F:1F90 00000000:0000 0A 00000002:00000003 00:00000000 00000000 1000 0 12345"
	s, keep, err := parseInet("tcp", line, false)
	if err != nil || !keep || s.Local != "127.0.0.1:8080" || s.TXQueue != 2 || s.RXQueue != 3 || s.Inode != 12345 || s.UID != "1000" {
		t.Fatalf("%+v %v %v", s, keep, err)
	}
	established := strings.Replace(line, " 0A ", " 01 ", 1)
	if _, keep, _ := parseInet("tcp", established, false); keep {
		t.Fatal("connected TCP shown by default")
	}
	if _, keep, _ := parseInet("tcp", established, true); !keep {
		t.Fatal("all mode omitted TCP")
	}
	bound := strings.Replace(line, " 0A ", " 07 ", 1)
	if s, keep, err := parseInet("udp", bound, false); err != nil || !keep || s.State != "BOUND" {
		t.Fatalf("UDP: %+v %v %v", s, keep, err)
	}
	if _, _, err := parseInet("tcp", "bad record", false); err == nil {
		t.Fatal("accepted malformed record")
	}
}

func TestUnixPathsAndStates(t *testing.T) {
	for _, tc := range []struct {
		typ, flags, state, path, want string
		all, keep                     bool
	}{
		{"0001", "00010000", "01", "/tmp/a socket", "LISTEN", false, true},
		{"0001", "00010000", "01", "  leading spaces", "LISTEN", false, true},
		{"0005", "00010000", "01", "@abstract service", "LISTEN", false, true},
		{"0002", "00000000", "01", "@dgram", "BOUND", false, true},
		{"0001", "00000000", "03", "/tmp/connected", "", false, false},
		{"0001", "00000000", "03", "", "CONNECTED", true, true},
		{"0002", "00000000", "01", "", "", false, false},
	} {
		t.Run(tc.typ+tc.path+tc.want, func(t *testing.T) {
			line := fmt.Sprintf("0000000000000000: 00000002 00000000 %s %s %s 42", tc.flags, tc.typ, tc.state)
			if tc.path != "" {
				line += " " + tc.path
			}
			s, keep, err := parseUnix(line, tc.all)
			if err != nil || keep != tc.keep {
				t.Fatalf("%+v %v %v", s, keep, err)
			}
			if keep {
				path := tc.path
				if path == "" {
					path = "(unnamed)"
				}
				if s.Local != path || s.State != tc.want || s.Inode != 42 {
					t.Fatalf("%+v", s)
				}
			}
		})
	}
}

func TestVSockRecord(t *testing.T) {
	b := make([]byte, 32)
	b[0] = unix.AF_VSOCK
	b[1] = unix.SOCK_STREAM
	b[2] = 10
	for offset, value := range map[int]uint32{4: 0xffffffff, 8: 5000, 12: 2, 16: 0xffffffff, 20: 123} {
		binary.NativeEndian.PutUint32(b[offset:], value)
	}
	s, keep, err := parseVSock(b, false)
	if err != nil || !keep || s.Local != "*:5000" || s.Remote != "2:*" || s.Inode != 123 {
		t.Fatalf("%+v %v %v", s, keep, err)
	}
	b[2] = 1
	if _, keep, _ := parseVSock(b, false); keep {
		t.Fatal("connected vsock shown by default")
	}
	if _, keep, _ := parseVSock(b, true); !keep {
		t.Fatal("all mode omitted vsock")
	}
	if _, _, err := parseVSock(b[:20], true); err == nil {
		t.Fatal("accepted short record")
	}
}

func TestScanFixtureSharedOwners(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, text string) {
		t.Helper()
		must(os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0755))
		must(os.WriteFile(filepath.Join(root, name), []byte(text), 0600))
	}
	must(os.Symlink("100", filepath.Join(root, "self")))
	for _, proto := range []string{"tcp", "tcp6", "udp", "udp6", "unix"} {
		write("net/"+proto, "header\n")
	}
	write("net/unix", "header\n0: 2 0 00010000 0001 01 42 @shared\n")
	for _, pid := range []string{"100", "101"} {
		write(pid+"/status", "Name:\tfixture\nPPid:\t1\nUid:\t0 0 0 0\n")
		write(pid+"/cmdline", "fixture\x00--arg with spaces\x00")
		must(os.MkdirAll(filepath.Join(root, pid, "fd"), 0755))
		for _, fd := range []string{"3", "9"} {
			must(os.Symlink("socket:[42]", filepath.Join(root, pid, "fd", fd)))
		}
	}
	// The parent has no socket FDs and must still be collected.
	write("1/status", "Name:\tparent supervisor\nPPid:\t0\nUid:\t0 0 0 0\nState:\tS (sleeping)\n")
	write("1/cmdline", "supervisor\x00--config\x00/path with spaces\x00")
	must(os.Symlink("/usr/bin/supervisor", filepath.Join(root, "1/exe")))
	must(os.Symlink("/work", filepath.Join(root, "1/cwd")))
	must(os.Symlink("/", filepath.Join(root, "1/root")))
	s, err := Scan(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Sockets) != 1 || len(s.Sockets[0].Owners) != 2 {
		t.Fatalf("%+v", s)
	}
	for _, owner := range s.Sockets[0].Owners {
		if fmt.Sprint(owner.FDs) != "[3 9]" || len(owner.Process.Arguments) != 2 || owner.Process.Arguments[1] != "--arg with spaces" {
			t.Fatalf("%+v", owner)
		}
	}
	parent := s.Sockets[0].Owners[0].Process.Parent
	if parent == nil || parent.PID != 1 || parent.Name != "parent supervisor" || parent.Executable != "/usr/bin/supervisor" || len(parent.Arguments) != 3 || parent.Arguments[2] != "/path with spaces" || parent.User == "" || parent.CWD != "/work" || len(parent.Errors) != 0 {
		t.Fatalf("parent metadata: %+v", parent)
	}
	if parent != s.Sockets[0].Owners[1].Process.Parent {
		t.Fatal("shared parent was collected more than once")
	}
	missing := readParentProcess(filepath.Join(root, "missing"), 999, map[string]string{})
	if missing.PID != 999 || len(missing.Errors) == 0 || missing.Name != "" {
		t.Fatalf("missing parent was not identified: %+v", missing)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Scan(ctx, root, false); err == nil {
		t.Fatal("canceled scan succeeded")
	}
}

// These real sockets verify /proc parsing, abstract names and inode-to-FD
// ownership together. Run outside a sandbox which prohibits socket creation.
func TestLiveDiscovery(t *testing.T) {
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	path := filepath.Join(t.TempDir(), "with spaces.sock")
	uds, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer uds.Close()
	abstract := "@sockets-test-" + strconv.Itoa(os.Getpid())
	abs, err := net.Listen("unix", abstract)
	if err != nil {
		t.Fatal(err)
	}
	defer abs.Close()
	dgram, err := net.ListenPacket("unixgram", abstract+"-dg")
	if err != nil {
		t.Fatal(err)
	}
	defer dgram.Close()
	client, err := net.Dial("tcp4", tcp.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	accepted, err := tcp.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()
	resourceDir := t.TempDir()
	expectedAccess := map[string]string{}
	for _, item := range []struct {
		name   string
		flags  int
		access string
	}{{"read-only", os.O_RDONLY, "read"}, {"write-only", os.O_WRONLY | os.O_APPEND, "write"}, {"read-write", os.O_RDWR, "read/write"}} {
		path := filepath.Join(resourceDir, item.name)
		if err := os.WriteFile(path, []byte("resource fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(path, item.flags, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		expectedAccess[path] = item.access
	}
	mappedPath := filepath.Join(resourceDir, "mapped-with-closed-fd")
	mappedFile, err := os.Create(mappedPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := mappedFile.Truncate(4096); err != nil {
		mappedFile.Close()
		t.Fatal(err)
	}
	memory, err := unix.Mmap(int(mappedFile.Fd()), 0, 4096, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE)
	mappedFile.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Munmap(memory)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	s, err := Scan(ctx, "/proc", false)
	if err != nil {
		t.Fatal(err)
	}
	var processInfo *Process
	for _, want := range []struct{ proto, addr string }{{"tcp", tcp.Addr().String()}, {"udp", udp.LocalAddr().String()}, {"unix", path}, {"unix", abstract}, {"unix", abstract + "-dg"}} {
		found := false
		for _, sock := range s.Sockets {
			if sock.Protocol == want.proto && sock.Local == want.addr {
				found = true
				owned := false
				for _, owner := range sock.Owners {
					if owner.Process.PID == os.Getpid() && len(owner.FDs) > 0 && owner.Process.Executable != "" {
						owned = true
						processInfo = owner.Process
					}
				}
				if !owned {
					t.Errorf("missing own process for %+v", sock)
				}
			}
		}
		if !found {
			t.Errorf("missing %s %s; warnings: %v", want.proto, want.addr, s.Warnings)
		}
	}
	if processInfo == nil {
		t.Fatal("live process details not collected")
	}
	if processInfo.Runtime == nil || !processInfo.Runtime.StatAvailable || processInfo.Runtime.CPUSeconds == nil || processInfo.Runtime.UptimeSeconds == nil || processInfo.Runtime.RSSBytes == nil {
		t.Fatalf("live runtime metrics missing: %+v", processInfo.Runtime)
	}
	if processInfo.Image == nil || processInfo.Image.Format != "ELF" || processInfo.Image.GoVersion == "" {
		t.Fatalf("live Go image metadata missing: %+v", processInfo.Image)
	}
	connected := false
	for _, held := range processInfo.Sockets {
		if held.Socket.Protocol == "tcp" && held.Socket.Local == client.LocalAddr().String() && held.Socket.State == "ESTABLISHED" {
			connected = true
		}
	}
	if !connected {
		t.Error("listening-mode process inventory omitted its connected socket")
	}
	mapped := false
	for _, file := range processInfo.Files {
		if want, ok := expectedAccess[file.Path]; ok && file.FD != nil {
			if file.Access != want {
				t.Errorf("%s access %q, want %q", file.Path, file.Access, want)
			}
			delete(expectedAccess, file.Path)
		}
		if file.Path == mappedPath && file.Source == "mmap" {
			mapped = true
			if file.Access != "read/write" {
				t.Errorf("mapped file access %q", file.Access)
			}
		}
	}
	if len(expectedAccess) != 0 {
		t.Errorf("open files missing from live inventory: %v", expectedAccess)
	}
	if !mapped {
		t.Error("mapped file with closed FD missing from live inventory")
	}
	for _, sock := range s.Sockets {
		if sock.Protocol == "tcp" && sock.Local == client.LocalAddr().String() {
			t.Error("connected TCP leaked into default view")
		}
	}
	all, err := Scan(ctx, "/proc", true)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sock := range all.Sockets {
		if sock.Protocol == "tcp" && sock.Local == client.LocalAddr().String() && sock.State == "ESTABLISHED" {
			found = true
		}
	}
	if !found {
		t.Error("all mode did not discover connected TCP")
	}
}

func TestLiveVSockWhenSupported(t *testing.T) {
	fd, err := unix.Socket(unix.AF_VSOCK, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Skipf("host does not provide usable vsock: %v", err)
	}
	defer unix.Close(fd)
	if err := unix.Bind(fd, &unix.SockaddrVM{CID: unix.VMADDR_CID_ANY, Port: unix.VMADDR_PORT_ANY}); err != nil {
		t.Skipf("no vsock transport: %v", err)
	}
	if err := unix.Listen(fd, 8); err != nil {
		t.Fatal(err)
	}
	addr, err := unix.Getsockname(fd)
	if err != nil {
		t.Fatal(err)
	}
	vm, ok := addr.(*unix.SockaddrVM)
	if !ok {
		t.Fatalf("unexpected address %T", addr)
	}
	sockets, err := scanVSock(context.Background(), false)
	if err != nil {
		t.Skipf("host lacks usable vsock diagnostics: %v", err)
	}
	for _, s := range sockets {
		if strings.HasSuffix(s.Local, ":"+strconv.FormatUint(uint64(vm.Port), 10)) && s.State == "LISTEN" && s.Inode != 0 {
			return
		}
	}
	t.Fatalf("vsock listener on port %d not found: %+v", vm.Port, sockets)
}
