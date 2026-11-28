//go:build linux

package discovery

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sockets/internal/worker"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func uintString(n uint64) string { return strconv.FormatUint(n, 10) }

const ScanTimeout = 15 * time.Second

type scanRequest struct {
	Proc string
	All  bool
}

func init() {
	worker.Register("scan", func(raw json.RawMessage) (any, error) {
		var request scanRequest
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), ScanTimeout)
		defer cancel()
		return scan(ctx, request.Proc, request.All)
	})
}

// All procfs, filesystem, executable and user-database I/O occurs in a
// disposable worker. A context alone cannot interrupt these system calls.
func Scan(ctx context.Context, proc string, all bool) (Snapshot, error) {
	var snapshot Snapshot
	err := worker.Call(ctx, ScanTimeout, "scan", scanRequest{proc, all}, &snapshot)
	if err == nil {
		restoreSharedProcesses(&snapshot)
	}
	return snapshot, err
}

// JSON transport expands shared pointers. Re-intern identities to preserve
// immutable shared process metadata and avoid repeated UI/CPU processing.
func restoreSharedProcesses(snapshot *Snapshot) {
	processes := map[int]*Process{}
	parents := map[int]*ParentProcess{}
	for i := range snapshot.Sockets {
		for j := range snapshot.Sockets[i].Owners {
			owner := &snapshot.Sockets[i].Owners[j]
			if owner.Process == nil {
				continue
			}
			p := owner.Process
			if shared := processes[p.PID]; shared != nil {
				owner.Process = shared
				continue
			}
			processes[p.PID] = p
			if p.Parent != nil {
				if shared := parents[p.Parent.PID]; shared != nil {
					p.Parent = shared
				} else {
					parents[p.Parent.PID] = p.Parent
				}
			}
		}
	}
}

func scan(ctx context.Context, proc string, all bool) (Snapshot, error) {
	start := time.Now()
	s := Snapshot{Time: start, Sockets: []Socket{}, Warnings: []string{}}
	if err := ctx.Err(); err != nil {
		return s, err
	}
	if _, err := os.Stat(filepath.Join(proc, "self")); err != nil {
		return s, fmt.Errorf("proc filesystem: %w", err)
	}
	s.Namespace, _ = os.Readlink(filepath.Join(proc, "self/ns/net"))
	if s.Namespace == "" {
		s.Namespace = "unknown"
		s.Warnings = append(s.Warnings, "could not identify current network namespace")
	}
	targets, err := findNamespaces(ctx, proc, s.Namespace, &s.Warnings)
	if err != nil {
		return s, err
	}
	dumps := make([]namespaceDump, len(targets))
	// Namespace scans are independent. Bound parallelism also bounds helper
	// processes, each of which may wait for a netlink receive timeout.
	jobs := make(chan int, len(targets))
	for i := range targets {
		jobs <- i
	}
	close(jobs)
	var workers sync.WaitGroup
	for worker := 0; worker < min(4, len(targets)); worker++ {
		workers.Go(func() {
			for i := range jobs {
				// Keep all states for per-process inventories; the main list's
				// discovery mode is applied only after ownership is associated.
				dumps[i] = scanNamespace(ctx, proc, targets[i], s.Namespace, true)
			}
		})
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return s, err
	}
	for i, target := range targets {
		dump := dumps[i]
		if dump.Protocols == nil {
			dump.Protocols = []string{}
		}
		info := NetworkNamespace{ID: target.id, Names: target.names, Protocols: dump.Protocols, SocketCount: len(dump.Sockets)}
		if !all {
			info.SocketCount = 0
			for _, sock := range dump.Sockets {
				if defaultVisible(sock) {
					info.SocketCount++
				}
			}
		}
		s.Namespaces = append(s.Namespaces, info)
		for _, warning := range dump.Warnings {
			s.Warnings = append(s.Warnings, target.id+": "+warning)
		}
		for _, sock := range dump.Sockets {
			sock.Namespace = target.id
			s.Sockets = append(s.Sockets, sock)
		}
	}
	if err := attachOwners(ctx, proc, &s, all); err != nil {
		return s, err
	}
	if !all {
		visible := make([]Socket, 0, len(s.Sockets))
		for _, sock := range s.Sockets {
			if defaultVisible(sock) {
				visible = append(visible, sock)
			}
		}
		s.Sockets = visible
	}
	sort.Slice(s.Sockets, func(i, j int) bool { return s.Sockets[i].Key() < s.Sockets[j].Key() })
	s.Duration = time.Since(start)
	return s, nil
}

func defaultVisible(s Socket) bool {
	switch s.Protocol {
	case "udp", "udp6":
		return true
	case "tcp", "tcp6":
		return s.State == "LISTEN"
	case "unix":
		return s.State == "LISTEN" || (s.Type == "DGRAM" && s.Local != "(unnamed)")
	case "vsock":
		return s.State == "LISTEN" || s.Type == "DGRAM"
	}
	return false
}

type namespaceDump struct {
	Namespace string   `json:"namespace"`
	Sockets   []Socket `json:"sockets"`
	Protocols []string `json:"protocols"`
	Warnings  []string `json:"warnings"`
	Error     string   `json:"error,omitempty"`
}

func readSocketTables(ctx context.Context, netDir string, all bool) namespaceDump {
	s := namespaceDump{Sockets: []Socket{}, Protocols: []string{}, Warnings: []string{}}
	for _, proto := range []string{"tcp", "tcp6", "udp", "udp6", "unix"} {
		if ctx.Err() != nil {
			return s
		}
		f, err := os.Open(filepath.Join(netDir, proto))
		if err != nil {
			// IPv6 tables are absent when IPv6 is disabled.
			if !os.IsNotExist(err) || !strings.HasSuffix(proto, "6") {
				s.Warnings = append(s.Warnings, proto+": "+err.Error())
			}
			continue
		}
		s.Protocols = append(s.Protocols, proto)
		scan := bufio.NewScanner(f)
		scan.Buffer(make([]byte, 4096), 1024*1024)
		line := 0
		for scan.Scan() {
			if err := ctx.Err(); err != nil {
				s.Warnings = append(s.Warnings, "socket table scan interrupted: "+err.Error())
				f.Close()
				return s
			}
			line++
			if line == 1 {
				continue
			}
			var sock Socket
			var keep bool
			if proto == "unix" {
				sock, keep, err = parseUnix(scan.Text(), all)
			} else {
				sock, keep, err = parseInet(proto, scan.Text(), all)
			}
			if err != nil {
				s.Warnings = append(s.Warnings, fmt.Sprintf("%s line %d: %v", proto, line, err))
				continue
			}
			if keep {
				s.Sockets = append(s.Sockets, sock)
			}
		}
		if err := scan.Err(); err != nil {
			s.Warnings = append(s.Warnings, proto+": "+err.Error())
		}
		f.Close()
	}
	return s
}

func parseInet(proto, line string, all bool) (Socket, bool, error) {
	f := strings.Fields(line)
	if len(f) < 10 {
		return Socket{}, false, fmt.Errorf("short socket record")
	}
	state, err := strconv.ParseUint(f[3], 16, 8)
	if err != nil {
		return Socket{}, false, err
	}
	udp := strings.HasPrefix(proto, "udp")
	if !all && !udp && state != 10 {
		return Socket{}, false, nil
	}
	local, err := inetAddress(f[1])
	if err != nil {
		return Socket{}, false, err
	}
	remote, err := inetAddress(f[2])
	if err != nil {
		return Socket{}, false, err
	}
	inode, err := strconv.ParseUint(f[9], 10, 64)
	if err != nil {
		return Socket{}, false, err
	}
	q := strings.Split(f[4], ":")
	if len(q) != 2 {
		return Socket{}, false, fmt.Errorf("invalid queues")
	}
	tx, err := strconv.ParseUint(q[0], 16, 64)
	if err != nil {
		return Socket{}, false, err
	}
	rx, err := strconv.ParseUint(q[1], 16, 64)
	if err != nil {
		return Socket{}, false, err
	}
	st := stateName(uint8(state))
	typ := "STREAM"
	if udp {
		typ = "DGRAM"
		if state == 7 {
			st = "BOUND"
		}
	}
	return Socket{Protocol: proto, Type: typ, State: st, Local: local, Remote: remote, Inode: inode, UID: f[7], TXQueue: tx, RXQueue: rx, QueuesAvailable: true, Owners: []Owner{}}, true, nil
}

func inetAddress(s string) (string, error) {
	p := strings.Split(s, ":")
	if len(p) != 2 {
		return "", fmt.Errorf("invalid address %q", s)
	}
	b, err := hex.DecodeString(p[0])
	if err != nil {
		return "", err
	}
	if len(b) != 4 && len(b) != 16 {
		return "", fmt.Errorf("invalid IP length")
	}
	// proc renders each native-endian 32-bit word in hexadecimal.
	for i := 0; i < len(b); i += 4 {
		n := binary.BigEndian.Uint32(b[i : i+4])
		binary.NativeEndian.PutUint32(b[i:i+4], n)
	}
	port, err := strconv.ParseUint(p[1], 16, 16)
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(net.IP(b).String(), uintString(port)), nil
}

// Split only the seven fixed fields: a Unix path may contain spaces.
func parseUnix(line string, all bool) (Socket, bool, error) {
	f := make([]string, 0, 7)
	for len(f) < 7 {
		line = strings.TrimLeft(line, " \t")
		i := strings.IndexAny(line, " \t")
		if i < 0 {
			if line != "" {
				f = append(f, line)
				line = ""
			}
			break
		}
		f = append(f, line[:i])
		line = line[i:]
	}
	if len(f) != 7 {
		return Socket{}, false, fmt.Errorf("short Unix record")
	}
	// The kernel inserts one space before the path. Preserve spaces which
	// belong to the socket name itself.
	path := strings.TrimPrefix(line, " ")
	flags, err := strconv.ParseUint(f[3], 16, 32)
	if err != nil {
		return Socket{}, false, err
	}
	typ, err := strconv.ParseUint(f[4], 16, 16)
	if err != nil {
		return Socket{}, false, err
	}
	state, err := strconv.ParseUint(f[5], 16, 8)
	if err != nil {
		return Socket{}, false, err
	}
	inode, err := strconv.ParseUint(f[6], 10, 64)
	if err != nil {
		return Socket{}, false, err
	}
	listening := flags&0x10000 != 0
	if !all && !listening && !(typ == 2 && path != "") {
		return Socket{}, false, nil
	}
	types := map[uint64]string{1: "STREAM", 2: "DGRAM", 5: "SEQPACKET"}
	st := map[uint64]string{1: "UNCONNECTED", 2: "CONNECTING", 3: "CONNECTED", 4: "DISCONNECTING"}[state]
	if st == "" {
		st = fmt.Sprintf("0x%02x", state)
	}
	if listening {
		st = "LISTEN"
	} else if typ == 2 && path != "" && state == 1 {
		st = "BOUND"
	}
	if path == "" {
		path = "(unnamed)"
	}
	return Socket{Protocol: "unix", Type: types[typ], State: st, Local: path, Inode: inode, Flags: f[3], Owners: []Owner{}}, true, nil
}

func stateName(s uint8) string {
	names := map[uint8]string{1: "ESTABLISHED", 2: "SYN-SENT", 3: "SYN-RECV", 4: "FIN-WAIT-1", 5: "FIN-WAIT-2", 6: "TIME-WAIT", 7: "CLOSED", 8: "CLOSE-WAIT", 9: "LAST-ACK", 10: "LISTEN", 11: "CLOSING", 12: "NEW-SYN-RECV"}
	if n, ok := names[s]; ok {
		return n
	}
	return fmt.Sprintf("0x%02x", s)
}
