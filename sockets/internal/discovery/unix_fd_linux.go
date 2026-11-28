//go:build linux

package discovery

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

type unixFDFallback struct {
	enabled          bool
	denied           int
	namespaceUnknown bool
}

func newUnixFDFallback(s *Snapshot) *unixFDFallback {
	f := &unixFDFallback{}
	for _, ns := range s.Namespaces {
		found := false
		for _, p := range ns.Protocols {
			if p == "unix" {
				found = true
			}
		}
		if !found {
			f.enabled = true
		}
	}
	return f
}
func (f *unixFDFallback) scan(ctx context.Context, pid int, held map[uint64][]int, index map[uint64][]int, s *Snapshot, all bool) error {
	if !f.enabled {
		return nil
	}
	needed := false
	for ino := range held {
		if len(index[ino]) == 0 {
			needed = true
			break
		}
	}
	if !needed {
		return nil
	}
	pidfd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		f.denied++
		return nil
	}
	defer unix.Close(pidfd)
	for ino, fds := range held {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(index[ino]) != 0 {
			continue
		}
		for _, n := range fds {
			fd, err := unix.PidfdGetfd(pidfd, n, 0)
			if err != nil {
				if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) || errors.Is(err, unix.ENOSYS) {
					f.denied++
					return nil
				}
				if !errors.Is(err, unix.EBADF) && !errors.Is(err, unix.ESRCH) {
					f.denied++
				}
				break
			}
			socket, keep, err := unixSocketFromFD(fd, ino)
			unix.Close(fd)
			if err != nil {
				continue
			}
			if !keep {
				break
			}
			index[ino] = []int{len(s.Sockets)}
			s.Sockets = append(s.Sockets, socket)
			if socket.Namespace == "unknown" {
				f.namespaceUnknown = true
			}
			found := false
			for i := range s.Namespaces {
				ns := &s.Namespaces[i]
				if ns.ID != socket.Namespace {
					continue
				}
				found = true
				if all || defaultVisible(socket) {
					ns.SocketCount++
				}
				has := false
				for _, p := range ns.Protocols {
					if p == "unix-fd" {
						has = true
					}
				}
				if !has {
					ns.Protocols = append(ns.Protocols, "unix-fd")
				}
				break
			}
			if !found {
				count := 0
				if all || defaultVisible(socket) {
					count = 1
				}
				s.Namespaces = append(s.Namespaces, NetworkNamespace{ID: socket.Namespace, Protocols: []string{"unix-fd"}, SocketCount: count})
			}
			break
		}
	}
	return nil
}
func (f *unixFDFallback) warnings(s *Snapshot) {
	if !f.enabled {
		return
	}
	s.Warnings = append(s.Warnings, "Unix socket diagnostics are unavailable in some namespaces; verified-FD fallback is active. Inaccessible and in-flight sockets may be omitted; non-listening stream states may be ambiguous.")
	if f.denied > 0 {
		s.Warnings = append(s.Warnings, fmt.Sprintf("cannot duplicate %d process/socket handles for Unix fallback (pidfd access requires ptrace permission)", f.denied))
	}
	if f.namespaceUnknown {
		s.Warnings = append(s.Warnings, "some Unix socket namespaces could not be verified and are labeled unknown")
	}
}

// The duplicate is never read, written or reconfigured. Fstat binds the inode
// observed during enumeration to a real socket before its metadata is queried.
func unixSocketFromFD(fd int, expected uint64) (Socket, bool, error) {
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return Socket{}, false, err
	}
	if stat.Ino != expected {
		return Socket{}, false, fmt.Errorf("socket FD was reused")
	}
	domain, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_DOMAIN)
	if err != nil || domain != unix.AF_UNIX {
		return Socket{}, false, err
	}
	typ, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_TYPE)
	if err != nil {
		return Socket{}, false, err
	}
	name, err := rawUnixSocketName(fd)
	if err != nil {
		return Socket{}, false, err
	}
	s := Socket{Protocol: "unix", Type: map[int]string{1: "STREAM", 2: "DGRAM", 5: "SEQPACKET"}[typ], State: "UNCONNECTED/CONNECTING", Local: "(unnamed)", LocalBytes: name, Inode: stat.Ino, Namespace: "unknown", Flags: "00000000", Owners: []Owner{}}
	setUnixName(&s, name)
	if s.Type == "" {
		s.Type = fmt.Sprintf("0x%x", typ)
	}
	listening, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ACCEPTCONN)
	if err != nil {
		return Socket{}, false, err
	}
	if listening != 0 {
		s.State = "LISTEN"
		s.Flags = "00010000"
	} else if _, err := unix.Getpeername(fd); err == nil {
		s.State = "CONNECTED"
	} else if typ == unix.SOCK_DGRAM {
		s.State = "UNCONNECTED"
		if s.Local != "(unnamed)" {
			s.State = "BOUND"
		}
	}
	nsfd, err := unix.IoctlRetInt(fd, unix.SIOCGSKNS)
	if err == nil {
		var ns unix.Stat_t
		if unix.Fstat(nsfd, &ns) == nil {
			s.Namespace = fmt.Sprintf("net:[%d]", ns.Ino)
		}
		unix.Close(nsfd)
	}
	return s, true, nil
}
func rawUnixSocketName(fd int) ([]byte, error) {
	var raw [256]byte
	length := uint32(len(raw))
	_, _, errno := unix.Syscall(unix.SYS_GETSOCKNAME, uintptr(fd), uintptr(unsafe.Pointer(&raw[0])), uintptr(unsafe.Pointer(&length)))
	if errno != 0 {
		return nil, errno
	}
	if length < 2 || int(length) > len(raw) || binaryFamily(raw[:2]) != unix.AF_UNIX {
		return nil, fmt.Errorf("invalid Unix socket address")
	}
	name := raw[2:length]
	if len(name) > 0 && name[0] != 0 {
		name = bytes.TrimRight(name, "\x00")
	}
	return append([]byte(nil), name...), nil
}
func binaryFamily(data []byte) uint16 { return binary.NativeEndian.Uint16(data) }
