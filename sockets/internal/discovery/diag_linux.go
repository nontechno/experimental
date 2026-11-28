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

func dumpSocketDiag(ctx context.Context, payload []byte, decode func([]byte) (Socket, bool, error)) ([]Socket, error) {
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
	request := make([]byte, 16+len(payload))
	order.PutUint32(request[:4], uint32(len(request)))
	order.PutUint16(request[4:6], 20)
	order.PutUint16(request[6:8], unix.NLM_F_REQUEST|unix.NLM_F_DUMP)
	order.PutUint32(request[8:12], 1)
	copy(request[16:], payload)
	if err = unix.Sendto(fd, request, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, err
	}
	result := []Socket{}
	consumed := 0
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
				consumed += len(msg.Data)
				if consumed > 32<<20 || len(result) >= directoryLimit {
					return nil, fmt.Errorf("socket diagnostic inventory exceeds resource limit")
				}
				s, keep, err := decode(msg.Data)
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
