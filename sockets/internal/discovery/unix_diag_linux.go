//go:build linux

package discovery

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"strconv"

	"golang.org/x/sys/unix"
)

// The binary unix_diag ABI preserves name boundaries, including embedded
// newlines and NULs. /proc/net/unix cannot safely represent those names.
func scanUnix(ctx context.Context, all bool) ([]Socket, error) {
	req := make([]byte, 24)
	req[0] = unix.AF_UNIX
	binary.NativeEndian.PutUint32(req[4:8], 0xffffffff)
	binary.NativeEndian.PutUint32(req[12:16], 1) // UDIAG_SHOW_NAME
	binary.NativeEndian.PutUint32(req[16:20], 0xffffffff)
	binary.NativeEndian.PutUint32(req[20:24], 0xffffffff)
	return dumpSocketDiag(ctx, req, func(data []byte) (Socket, bool, error) { return parseUnixDiag(data, all) })
}
func parseUnixDiag(data []byte, all bool) (Socket, bool, error) {
	if len(data) < 16 || data[0] != unix.AF_UNIX {
		return Socket{}, false, fmt.Errorf("invalid Unix diagnostic record")
	}
	typ, state := data[1], data[2]
	s := Socket{Protocol: "unix", Type: map[byte]string{1: "STREAM", 2: "DGRAM", 5: "SEQPACKET"}[typ], State: stateName(state), Local: "(unnamed)", Inode: uint64(binary.NativeEndian.Uint32(data[4:8])), Flags: "00000000", Owners: []Owner{}}
	if s.Type == "" {
		s.Type = fmt.Sprintf("0x%02x", typ)
	}
	attributes := data[16:]
	for len(attributes) > 0 {
		if len(attributes) < 4 {
			return Socket{}, false, fmt.Errorf("short Unix diagnostic attribute")
		}
		length, kind := int(binary.NativeEndian.Uint16(attributes[:2])), binary.NativeEndian.Uint16(attributes[2:4])&0x3fff
		if length < 4 || length > len(attributes) {
			return Socket{}, false, fmt.Errorf("invalid Unix diagnostic attribute length")
		}
		if kind == 0 { // UNIX_DIAG_NAME
			name := attributes[4:length]
			if len(name) > 0 {
				if name[0] != 0 {
					name = bytes.TrimRight(name, "\x00")
				}
				setUnixName(&s, name)
			}
		}
		aligned := (length + 3) &^ 3
		if aligned > len(attributes) {
			if length == len(attributes) {
				break
			}
			return Socket{}, false, fmt.Errorf("truncated Unix diagnostic attribute padding")
		}
		attributes = attributes[aligned:]
	}
	switch state {
	case 1:
		s.State = "CONNECTED"
	case 2:
		s.State = "CONNECTING"
	case 7:
		s.State = "UNCONNECTED"
	case 10:
		s.State = "LISTEN"
		s.Flags = "00010000"
	}
	if typ == unix.SOCK_DGRAM && state == 7 && s.Local != "(unnamed)" {
		s.State = "BOUND"
	}
	return s, all || defaultVisible(s), nil
}
func quotedSocketName(name []byte) string {
	quoted := strconv.Quote(string(name))
	return quoted[1 : len(quoted)-1]
}

func appendUnixDiagnostics(ctx context.Context, dump *namespaceDump, all bool) {
	sockets, err := scanUnix(ctx, all)
	if err != nil {
		dump.Warnings = append(dump.Warnings, "Unix socket diagnostics unavailable: "+err.Error())
		return
	}
	dump.Sockets = append(dump.Sockets, sockets...)
	dump.Protocols = append(dump.Protocols, "unix")
}

func setUnixName(s *Socket, name []byte) {
	s.LocalBytes = append([]byte(nil), name...)
	if len(name) == 0 {
		return
	}
	if name[0] == 0 {
		s.Local = "@" + quotedSocketName(name[1:])
		return
	}
	s.Local = quotedSocketName(name)
	if s.Local[0] == '@' {
		s.Local = "\\x40" + s.Local[1:]
	}
}
