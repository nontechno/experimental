//go:build linux

package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// The test executable supports the same re-exec protocol as cmd/sockets.
func TestMain(m *testing.M) {
	RunNamespaceHelper()
	if len(os.Args) == 2 && os.Args[1] == "--test-netns-listener" {
		listener, err := net.Listen("tcp4", "0.0.0.0:0")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer listener.Close()
		ns, _ := os.Readlink("/proc/self/ns/net")
		json.NewEncoder(os.Stdout).Encode(struct{ Namespace, Address string }{ns, listener.Addr().String()})
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestMultipleNamespaceFixture(t *testing.T) {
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
	link("net", "100/net")
	for _, p := range []struct{ base, id string }{{"100", "100"}, {"200", "200"}, {"201", "200"}, {"100/task/101", "300"}} {
		link(p.base+"/ns/net", "net:["+p.id+"]")
	}
	for _, base := range []string{"100", "201", "100/task/101"} {
		for _, proto := range []string{"tcp", "tcp6", "udp", "udp6", "unix"} {
			write(base+"/net/"+proto, "header\n")
		}
	}
	inet := func(ino int) string {
		return fmt.Sprintf("header\n0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000 1000 0 %d\n", ino)
	}
	write("100/net/tcp", inet(11))
	write("201/net/tcp", inet(22))
	write("100/task/101/net/unix", "header\n0: 2 0 00010000 0001 01 33 @thread-ns\n")
	// A namespace kept alive by an FD need not have a member process.
	link("100/fd/4", "net:[400]")
	// A process can hold a socket created in another network namespace.
	link("100/fd/5", "socket:[22]")
	link("100/fd/6", "socket:[33]")
	link("200/fd/8", "socket:[22]")
	for _, pid := range []string{"100", "200"} {
		write(pid+"/status", "Name:\tfixture\nUid:\t1000 1000 1000 1000\n")
	}
	s, err := Scan(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	if s.Namespace != "net:[100]" || len(s.Namespaces) != 4 || len(s.Sockets) != 3 {
		t.Fatalf("wrong deduplication or scope: %+v", s)
	}
	for _, sock := range s.Sockets {
		switch sock.Inode {
		case 11:
			if sock.Namespace != "net:[100]" {
				t.Fatal(sock)
			}
		case 22:
			if sock.Namespace != "net:[200]" || len(sock.Owners) != 2 {
				t.Fatalf("foreign-namespace FD ownership lost: %+v", sock)
			}
		case 33:
			if sock.Namespace != "net:[300]" {
				t.Fatal(sock)
			}
		default:
			t.Fatal(sock)
		}
	}
	if !strings.Contains(strings.Join(s.Warnings, "\n"), "net:[400]") {
		t.Fatal("unreadable namespace was not reported")
	}
	a := Socket{Namespace: "net:[100]", Protocol: "tcp", Inode: 1, Local: "127.0.0.1:80"}
	b := a
	b.Namespace = "net:[200]"
	if a.Key() == b.Key() {
		t.Fatal("socket identity ignores namespace")
	}
}

func TestNamespaceHelperCurrentNamespace(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	before, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	dump, err := scanNamespaceHelper(context.Background(), namespaceTarget{id: before, refs: []string{"/proc/self/ns/net"}}, false, true)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sock := range dump.Sockets {
		if sock.Protocol == "tcp" && sock.Local == listener.Addr().String() {
			found = true
		}
	}
	if !found || dump.Namespace != before {
		t.Fatalf("helper scanned wrong namespace or missed listener: %+v", dump)
	}
	after, _ := os.Readlink("/proc/self/ns/net")
	if after != before {
		t.Fatal("helper changed the parent network namespace")
	}
}

func TestLiveMultipleNamespacesWhenPermitted(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable, "--test-netns-listener")
	command.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWNET}
	input, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		input.Close()
		output.Close()
		if os.IsPermission(err) {
			t.Skipf("host does not permit creating a test network namespace: %v", err)
		}
		t.Fatal(err)
	}
	waited := false
	defer func() {
		input.Close()
		if !waited {
			command.Wait()
		}
	}()
	var listener struct{ Namespace, Address string }
	if err := json.NewDecoder(output).Decode(&listener); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Readlink("/proc/self/ns/net")
	if before == listener.Namespace {
		t.Fatal("child did not enter an isolated namespace")
	}
	s, err := Scan(ctx, "/proc", false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sock := range s.Sockets {
		if sock.Namespace == listener.Namespace && sock.Protocol == "tcp" && sock.Local == listener.Address {
			for _, owner := range sock.Owners {
				if owner.Process.PID == command.Process.Pid {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("listener in child namespace missing or misattributed; warnings: %v", s.Warnings)
	}
	after, _ := os.Readlink("/proc/self/ns/net")
	if after != before {
		t.Fatal("scanner changed its own namespace")
	}

	// Keep only a namespace FD alive, then remove its final member process.
	// This forces discovery through the FD and table reads via the helper.
	namespaceFile, err := os.Open(fmt.Sprintf("/proc/%d/ns/net", command.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer namespaceFile.Close()
	input.Close()
	if err := command.Wait(); err != nil {
		t.Fatal(err)
	}
	waited = true
	s, err = Scan(ctx, "/proc", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, namespace := range s.Namespaces {
		if namespace.ID == listener.Namespace {
			if len(namespace.Protocols) == 0 {
				t.Fatalf("FD-only namespace was not scanned by helper: %v", s.Warnings)
			}
			return
		}
	}
	t.Fatalf("namespace kept alive only by an FD was not discovered: %+v", s.Namespaces)
}

func TestMountPathUnescaping(t *testing.T) {
	if got := unescapeMountPath(`/run/netns/space\040and\134slash`); got != "/run/netns/space and\\slash" {
		t.Fatal(got)
	}
}
