//go:build linux

package discovery

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func unixDiagRecord(name []byte, typ, state byte) []byte {
	size := 4 + len(name)
	data := make([]byte, 16+(size+3)&^3)
	data[0] = unix.AF_UNIX
	data[1] = typ
	data[2] = state
	binary.NativeEndian.PutUint32(data[4:8], 42)
	binary.NativeEndian.PutUint16(data[16:18], uint16(size))
	copy(data[20:], name)
	return data
}
func TestUnixDiagNamesRemainOneRecord(t *testing.T) {
	name := []byte("\x00actual\n0: 2 0 00010000 0001 01 999 @fake\x00\xff\\")
	s, keep, err := parseUnixDiag(unixDiagRecord(name, unix.SOCK_STREAM, 10), false)
	if err != nil || !keep || s.Inode != 42 || s.State != "LISTEN" {
		t.Fatalf("%+v %v %v", s, keep, err)
	}
	if !bytes.Equal(s.LocalBytes, name) || strings.ContainsAny(s.Local, "\n\x00\xff") || !strings.Contains(s.Local, `\n`) {
		t.Fatalf("name was lost or not escaped: %q (%x)", s.Local, s.LocalBytes)
	}
	for _, bad := range [][]byte{{}, make([]byte, 15), append(unixDiagRecord([]byte("\x00a"), 1, 10), 1)} {
		if _, _, err := parseUnixDiag(bad, true); err == nil {
			t.Fatal("malformed record accepted")
		}
	}
}
func TestLiveUnixNamesCannotInjectRows(t *testing.T) {
	prefix := fmt.Sprintf("@sockets-binary-%d", os.Getpid())
	names := []string{prefix + "\n0: 2 0 00010000 0001 01 987654321 @sockets-phantom", prefix + "\x00tail\xff", filepath.Join(t.TempDir(), "name\nwith newline.sock")}
	var listeners []net.Listener
	defer func() {
		for _, l := range listeners {
			l.Close()
		}
	}()
	for _, name := range names {
		l, err := net.Listen("unix", name)
		if err != nil {
			t.Fatal(err)
		}
		listeners = append(listeners, l)
	}
	snapshot, err := Scan(context.Background(), "/proc", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		raw := []byte(name)
		display := quotedSocketName(raw)
		if raw[0] == '@' {
			raw[0] = 0
			display = "@" + quotedSocketName(raw[1:])
		}
		count := 0
		for _, s := range snapshot.Sockets {
			if s.Local == "@sockets-phantom" && s.Inode == 987654321 {
				t.Fatal("injected phantom socket discovered")
			}
			if s.Protocol == "unix" && bytes.Equal(s.LocalBytes, raw) {
				count++
				if s.Local != display {
					t.Fatalf("display=%q, want %q", s.Local, display)
				}
			}
		}
		if count != 1 {
			t.Fatalf("name %q found %d times; warnings=%v", name, count, snapshot.Warnings)
		}
	}
}
func FuzzUnixDiagRecords(f *testing.F) {
	f.Add(unixDiagRecord([]byte("\x00socket"), 1, 10))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4096 {
			return
		}
		parseUnixDiag(data, true)
	})
}
