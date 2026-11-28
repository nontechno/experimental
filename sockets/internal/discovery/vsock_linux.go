//go:build linux

package discovery

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Linux exposes vsock through NETLINK_SOCK_DIAG rather than /proc/net/vsock.
// Layouts follow include/uapi/linux/vm_sockets_diag.h in the Linux kernel.
func scanVSock(ctx context.Context, all bool) ([]Socket, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_SOCK_DIAG)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	if err = unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, err
	}
	if err = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 1}); err != nil {
		return nil, err
	}
	if err = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_SNDTIMEO, &unix.Timeval{Sec: 1}); err != nil {
		return nil, err
	}
	order := binary.NativeEndian
	req := make([]byte, 40) // nlmsghdr + vsock_diag_req
	order.PutUint32(req[0:4], uint32(len(req)))
	order.PutUint16(req[4:6], 20) // SOCK_DIAG_BY_FAMILY
	order.PutUint16(req[6:8], unix.NLM_F_REQUEST|unix.NLM_F_DUMP)
	order.PutUint32(req[8:12], 1)
	req[16] = unix.AF_VSOCK
	order.PutUint32(req[20:24], 0xffffffff) // all states; filter after decoding
	order.PutUint32(req[32:36], 0xffffffff)
	order.PutUint32(req[36:40], 0xffffffff)
	if err = unix.Sendto(fd, req, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, err
	}
	result := []Socket{}
	buf := make([]byte, 256*1024)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, _, flags, from, err := unix.Recvmsg(fd, buf, nil, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if flags&unix.MSG_TRUNC != 0 {
			return nil, fmt.Errorf("truncated diagnostic response")
		}
		addr, ok := from.(*unix.SockaddrNetlink)
		if !ok || addr.Pid != 0 {
			continue
		}
		msgs, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return nil, err
		}
		for _, msg := range msgs {
			if msg.Header.Seq != 1 {
				continue
			}
			if msg.Header.Flags&unix.NLM_F_DUMP_INTR != 0 {
				return nil, fmt.Errorf("kernel interrupted socket dump; refresh to retry")
			}
			switch msg.Header.Type {
			case unix.NLMSG_DONE:
				if len(msg.Data) >= 4 {
					code := int32(order.Uint32(msg.Data))
					if code < 0 {
						return nil, syscall.Errno(-code)
					}
				}
				return result, nil
			case unix.NLMSG_ERROR:
				if len(msg.Data) < 4 {
					return nil, fmt.Errorf("short netlink error")
				}
				code := int32(order.Uint32(msg.Data))
				if code != 0 {
					return nil, syscall.Errno(-code)
				}
			case 20:
				s, keep, err := parseVSock(msg.Data, all)
				if err != nil {
					return nil, err
				}
				if keep {
					result = append(result, s)
				}
			}
		}
	}
}

func parseVSock(b []byte, all bool) (Socket, bool, error) {
	if len(b) < 32 || b[0] != unix.AF_VSOCK {
		return Socket{}, false, fmt.Errorf("invalid vsock diagnostic record")
	}
	o := binary.NativeEndian
	typ, state := b[1], b[2]
	if !all && state != 10 && typ != unix.SOCK_DGRAM {
		return Socket{}, false, nil
	}
	types := map[byte]string{unix.SOCK_STREAM: "STREAM", unix.SOCK_DGRAM: "DGRAM", unix.SOCK_SEQPACKET: "SEQPACKET"}
	endpoint := func(cid, port uint32) string {
		c, p := uintString(uint64(cid)), uintString(uint64(port))
		if cid == 0xffffffff {
			c = "*"
		}
		if port == 0xffffffff {
			p = "*"
		}
		return c + ":" + p
	}
	st := stateName(state)
	if typ == unix.SOCK_DGRAM && state == 7 {
		st = "BOUND"
	}
	return Socket{Protocol: "vsock", Type: types[typ], State: st, Local: endpoint(o.Uint32(b[4:8]), o.Uint32(b[8:12])), Remote: endpoint(o.Uint32(b[12:16]), o.Uint32(b[16:20])), Inode: uint64(o.Uint32(b[20:24])), Owners: []Owner{}}, true, nil
}
