//go:build linux

package discovery

import (
	"context"
	"encoding/binary"
	"fmt"

	"golang.org/x/sys/unix"
)

// Linux exposes vsock through NETLINK_SOCK_DIAG rather than /proc/net/vsock.
// Layouts follow include/uapi/linux/vm_sockets_diag.h in the Linux kernel.
func scanVSock(ctx context.Context, all bool) ([]Socket, error) {
	order := binary.NativeEndian
	req := make([]byte, 24) // vsock_diag_req
	req[0] = unix.AF_VSOCK
	order.PutUint32(req[4:8], 0xffffffff) // all states; filter after decoding
	order.PutUint32(req[16:20], 0xffffffff)
	order.PutUint32(req[20:24], 0xffffffff)
	return dumpSocketDiag(ctx, req, func(data []byte) (Socket, bool, error) { return parseVSock(data, all) })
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
