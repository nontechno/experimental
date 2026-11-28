//go:build linux

package discovery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func attachOwners(ctx context.Context, proc string, s *Snapshot, all bool) error {
	byInode := map[uint64][]int{}
	for i, sock := range s.Sockets {
		if sock.Inode != 0 {
			byInode[sock.Inode] = append(byInode[sock.Inode], i)
		}
	}
	entries, err := readDirectory(proc)
	if err != nil {
		return err
	}
	denied := 0
	host := readRuntimeHost(proc)
	users := map[string]string{}
	parents := map[string]*ParentProcess{}
	fallback := newUnixFDFallback(s)
	if proc != "/proc" {
		fallback.enabled = false
	}
	defer fallback.warnings(s)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		inaccessible, err := attachProcess(ctx, proc, pid, s, byInode, all, host, users, parents, fallback)
		if err != nil {
			return err
		}
		if inaccessible {
			denied++
		}

	}
	for i := range s.Sockets {
		sort.Slice(s.Sockets[i].Owners, func(a, b int) bool { return s.Sockets[i].Owners[a].Process.PID < s.Sockets[i].Owners[b].Process.PID })
	}
	if denied > 0 {
		s.Warnings = append(s.Warnings, fmt.Sprintf("permission denied reading %d process FD directories; run with elevated privileges for more owner details", denied))
	}
	return nil
}

func readProcess(base string, pid, fdCount int) *Process {
	p := &Process{PID: pid, FDCount: fdCount, Status: map[string]string{}, Namespaces: map[string]string{}, Sockets: []ProcessSocket{}, Files: []ProcessFile{}}
	read := func(name string) string {
		b, err := readMetadata(filepath.Join(base, name))
		if err != nil {
			p.Errors = append(p.Errors, name+": "+err.Error())
			return ""
		}
		return string(b)
	}
	for _, line := range strings.Split(read("status"), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok {
			p.Status[k] = strings.TrimSpace(v)
		}
	}
	p.Name = p.Status["Name"]
	p.PPID, _ = strconv.Atoi(p.Status["PPid"])
	cmd := strings.TrimSuffix(read("cmdline"), "\x00")
	if cmd != "" {
		p.Arguments = strings.Split(cmd, "\x00")
	}
	link := func(name string) string {
		v, err := os.Readlink(filepath.Join(base, name))
		if err != nil {
			p.Errors = append(p.Errors, name+": "+err.Error())
		}
		return v
	}
	p.Executable = link("exe")
	p.CWD = link("cwd")
	p.Root = link("root")
	if entries, err := readDirectory(filepath.Join(base, "ns")); err == nil {
		for _, e := range entries {
			p.Namespaces[e.Name()] = link("ns/" + e.Name())
		}
	}
	p.Cgroup = strings.TrimSpace(read("cgroup"))
	p.IO = strings.TrimSpace(read("io"))
	p.Limits = strings.TrimSpace(read("limits"))
	return p
}

func processUser(value string, users map[string]string) string {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return ""
	}
	uid := fields[0]
	if name, ok := users[uid]; ok {
		return name
	}
	name := uid
	if u, err := user.LookupId(uid); err == nil {
		name = u.Username
	}
	users[uid] = name
	return name
}

func readParentProcess(base string, pid int, users map[string]string) *ParentProcess {
	p := &ParentProcess{PID: pid}
	read := func(name string) string {
		data, err := readMetadata(filepath.Join(base, name))
		if err != nil {
			p.Errors = append(p.Errors, name+": "+err.Error())
		}
		return string(data)
	}
	status := map[string]string{}
	for _, line := range strings.Split(read("status"), "\n") {
		if key, value, ok := strings.Cut(line, ":"); ok {
			status[key] = strings.TrimSpace(value)
		}
	}
	p.Name = status["Name"]
	p.PPID, _ = strconv.Atoi(status["PPid"])
	p.State = status["State"]
	p.User = processUser(status["Uid"], users)
	if cmd := strings.TrimSuffix(read("cmdline"), "\x00"); cmd != "" {
		p.Arguments = strings.Split(cmd, "\x00")
	}
	for _, link := range []struct {
		name   string
		target *string
	}{{"exe", &p.Executable}, {"cwd", &p.CWD}, {"root", &p.Root}} {
		value, err := os.Readlink(filepath.Join(base, link.name))
		if err != nil {
			p.Errors = append(p.Errors, link.name+": "+err.Error())
		}
		*link.target = value
	}
	return p
}

func attachProcess(ctx context.Context, proc string, pid int, s *Snapshot, byInode map[uint64][]int, all bool, host runtimeHost, users map[string]string, parents map[string]*ParentProcess, fallback *unixFDFallback) (bool, error) {
	directory, err := os.OpenFile(filepath.Join(proc, strconv.Itoa(pid)), unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return os.IsPermission(err), nil
	}
	defer directory.Close()
	// Resolving every relative proc entry through this handle binds reads
	// to one PID generation even if the numeric PID is reused.
	base := filepath.Join("/proc/self/fd", strconv.Itoa(int(directory.Fd())))
	fds, err := readDirectory(filepath.Join(base, "fd"))
	if err != nil {
		if errors.Is(err, errMetadataLimit) {
			s.Warnings = append(s.Warnings, err.Error())
		}
		return os.IsPermission(err), nil
	}
	s.ProcessesScanned++
	matches := map[uint64][]int{}
	var records []fdRecord
	for _, fd := range fds {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		n, err := strconv.Atoi(fd.Name())
		if err != nil {
			continue
		}
		target, err := os.Readlink(filepath.Join(base, "fd", fd.Name()))
		records = append(records, fdRecord{fd: n, target: target, err: err})
		if err != nil {
			continue
		}
		if !strings.HasPrefix(target, "socket:[") || !strings.HasSuffix(target, "]") {
			continue
		}
		ino, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]"), 10, 64)
		if err != nil {
			continue
		}
		matches[ino] = append(matches[ino], n)
	}
	if err := fallback.scan(ctx, pid, matches, byInode, s, all); err != nil {
		return false, err
	}
	visibleOwner := false
	for ino := range matches {
		for _, i := range byInode[ino] {
			if all || defaultVisible(s.Sockets[i]) {
				visibleOwner = true
				break
			}
		}
		if visibleOwner {
			break
		}
	}
	if !visibleOwner {
		return false, nil
	}
	p := readProcess(base, pid, len(fds))
	p.Runtime = readRuntime(base, p, host)
	p.Image = inspectImage(filepath.Join(base, "exe"))
	if err := readProcessResources(ctx, base, p, records, matches, byInode, s.Sockets); err != nil {
		return false, err
	}
	p.User = processUser(p.Status["Uid"], users)
	if p.PPID > 0 {
		p.Parent = readPinnedParent(proc, p.PPID, users, parents)
	}
	if proc == "/proc" {
		status, err := readMetadata(filepath.Join(base, "stat"))
		if err != nil || len(status) == 0 {
			return false, nil
		}
	}

	for ino, fds := range matches {
		sort.Ints(fds)
		for _, i := range byInode[ino] {
			s.Sockets[i].Owners = append(s.Sockets[i].Owners, Owner{Process: p, FDs: fds})
		}
	}
	return false, nil
}

func readPinnedParent(proc string, pid int, users map[string]string, cache map[string]*ParentProcess) *ParentProcess {
	directory, err := os.OpenFile(filepath.Join(proc, strconv.Itoa(pid)), unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return &ParentProcess{PID: pid, Errors: []string{"parent process: " + err.Error()}}
	}
	defer directory.Close()
	info, err := directory.Stat()
	if err != nil {
		return &ParentProcess{PID: pid, Errors: []string{"parent identity: " + err.Error()}}
	}
	stat := info.Sys().(*syscall.Stat_t)
	key := fmt.Sprintf("%d:%d:%d", pid, stat.Dev, stat.Ino)
	if p := cache[key]; p != nil {
		return p
	}
	base := filepath.Join("/proc/self/fd", strconv.Itoa(int(directory.Fd())))
	p := readParentProcess(base, pid, users)
	cache[key] = p
	return p
}
