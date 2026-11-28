//go:build linux

package discovery

import (
	"context"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func attachOwners(ctx context.Context, proc string, s *Snapshot, all bool) error {
	byInode := map[uint64][]int{}
	for i, sock := range s.Sockets {
		if sock.Inode != 0 {
			byInode[sock.Inode] = append(byInode[sock.Inode], i)
		}
	}
	entries, err := os.ReadDir(proc)
	if err != nil {
		return err
	}
	denied := 0
	host := readRuntimeHost(proc)
	users := map[string]string{}
	parents := map[int]*ParentProcess{}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		base := filepath.Join(proc, entry.Name())
		fds, err := os.ReadDir(filepath.Join(base, "fd"))
		if err != nil {
			if os.IsPermission(err) {
				denied++
			}
			continue
		}
		s.ProcessesScanned++
		matches := map[uint64][]int{}
		var records []fdRecord
		for _, fd := range fds {
			if err := ctx.Err(); err != nil {
				return err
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
			continue
		}
		p := readProcess(base, pid, len(fds))
		p.Runtime = readRuntime(base, p, host)
		p.Image = inspectImage(filepath.Join(base, "exe"))
		if err := readProcessResources(ctx, base, p, records, matches, byInode, s.Sockets); err != nil {
			return err
		}
		p.User = processUser(p.Status["Uid"], users)
		if p.PPID > 0 {
			parent, ok := parents[p.PPID]
			if !ok {
				parent = readParentProcess(filepath.Join(proc, strconv.Itoa(p.PPID)), p.PPID, users)
				parents[p.PPID] = parent
			}
			p.Parent = parent
		}
		for ino, fds := range matches {
			sort.Ints(fds)
			for _, i := range byInode[ino] {
				s.Sockets[i].Owners = append(s.Sockets[i].Owners, Owner{Process: p, FDs: fds})
			}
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
		b, err := os.ReadFile(filepath.Join(base, name))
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
	if entries, err := os.ReadDir(filepath.Join(base, "ns")); err == nil {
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
		data, err := os.ReadFile(filepath.Join(base, name))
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
