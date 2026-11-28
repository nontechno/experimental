//go:build linux

package discovery

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

type fdRecord struct {
	fd     int
	target string
	err    error
}

func readProcessResources(ctx context.Context, base string, p *Process, records []fdRecord, held map[uint64][]int, index map[uint64][]int, sockets []Socket) error {
	unresolved := 0
	for inode, fds := range held {
		sort.Ints(fds)
		if len(index[inode]) == 0 {
			p.Sockets = append(p.Sockets, ProcessSocket{FDs: fds, Socket: Socket{Protocol: "unknown", Type: "unknown", State: "unavailable", Local: fmt.Sprintf("socket:[%d]", inode), Inode: inode, Owners: []Owner{}}})
			unresolved++
			continue
		}
		for _, i := range index[inode] {
			socket := sockets[i]
			socket.Owners = []Owner{}
			p.Sockets = append(p.Sockets, ProcessSocket{FDs: fds, Socket: socket, Resolved: true})
		}
	}
	sort.Slice(p.Sockets, func(i, j int) bool { return p.Sockets[i].FDs[0] < p.Sockets[j].FDs[0] })
	if unresolved > 0 {
		p.Errors = append(p.Errors, fmt.Sprintf("%d held socket inode(s) have unavailable protocol metadata; their FDs and inodes are listed (unsupported family, inaccessible namespace, or scan-time change)", unresolved))
	}
	sort.Slice(records, func(i, j int) bool { return records[i].fd < records[j].fd })
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.HasPrefix(record.target, "socket:[") {
			continue
		}
		p.Files = append(p.Files, readDescriptor(base, record))
	}
	for _, ref := range []struct{ source, path string }{{"cwd", p.CWD}, {"root", p.Root}, {"exe", p.Executable}} {
		if ref.path == "" {
			continue
		}
		p.Files = append(p.Files, readReference(base, ref.source, ref.path))
	}
	if err := readMappedFiles(ctx, filepath.Join(base, "maps"), p); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p.Errors = append(p.Errors, "mapped files: "+err.Error())
	}
	return nil
}

func resourceName(path string) string { return filepath.Base(strings.TrimSuffix(path, " (deleted)")) }

func readFDInfo(path string, file *ProcessFile) {
	f, err := os.Open(path)
	if err != nil {
		file.Errors = append(file.Errors, "fdinfo: "+err.Error())
		return
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	found := map[string]bool{}
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch key {
		case "flags":
			file.Flags = value
			flags, err := strconv.ParseUint(value, 8, 64)
			if err != nil {
				file.Errors = append(file.Errors, "fdinfo flags: "+err.Error())
			} else {
				file.Access = accessMode(flags)
			}
		case "pos":
			position, err := strconv.ParseInt(value, 10, 64)
			if err == nil {
				file.Position = &position
			} else {
				file.Errors = append(file.Errors, "fdinfo position: "+err.Error())
			}
		case "mnt_id":
			file.MountID = value
		case "ino":
			inode, err := strconv.ParseUint(value, 10, 64)
			if err == nil {
				file.Inode = inode
			} else {
				file.Errors = append(file.Errors, "fdinfo inode: "+err.Error())
			}
		default:
			continue
		}
		found[key] = true
		// Avoid reading potentially large eventfd/inotify/epoll detail tails.
		if len(found) == 4 {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		file.Errors = append(file.Errors, "fdinfo: "+err.Error())
	}
	if !found["flags"] {
		file.Errors = append(file.Errors, "fdinfo: access flags unavailable")
	}
}

func accessMode(flags uint64) string {
	if flags&unix.O_PATH != 0 {
		return "path only"
	}
	switch flags & unix.O_ACCMODE {
	case unix.O_RDONLY:
		return "read"
	case unix.O_WRONLY:
		return "write"
	case unix.O_RDWR:
		return "read/write"
	default:
		return "unknown"
	}
}

// Preserve mapped files whose original FD has been closed, grouping mapping
// regions by file identity and retaining all permission combinations.
func readMappedFiles(ctx context.Context, path string, p *Process) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	type mapping struct {
		file                 ProcessFile
		modes                map[string]bool
		read, write, execute bool
	}
	files := map[string]*mapping{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		fields, pathname := mappingFields(scanner.Text())
		if len(fields) != 5 {
			return fmt.Errorf("malformed maps record")
		}
		inode, err := strconv.ParseUint(fields[4], 10, 64)
		if err != nil {
			return fmt.Errorf("maps inode: %w", err)
		}
		if inode == 0 || pathname == "" || strings.HasPrefix(pathname, "[") {
			continue
		}
		key := fields[3] + "/" + fields[4] + "/" + pathname
		m := files[key]
		if m == nil {
			m = &mapping{file: ProcessFile{Source: "mmap", Name: resourceName(pathname), Path: pathname, Kind: "mapped file", Inode: inode, Device: fields[3], Deleted: strings.HasSuffix(pathname, " (deleted)")}, modes: map[string]bool{}}
			files[key] = m
		}
		mode := fields[1]
		m.modes[mode] = true
		m.file.Regions++
		m.read = m.read || strings.Contains(mode, "r")
		m.write = m.write || strings.Contains(mode, "w")
		m.execute = m.execute || strings.Contains(mode, "x")
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	keys := make([]string, 0, len(files))
	for key := range files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		m := files[key]
		var modes []string
		for mode := range m.modes {
			modes = append(modes, mode)
		}
		sort.Strings(modes)
		m.file.Mode = strings.Join(modes, ",")
		switch {
		case m.read && m.write:
			m.file.Access = "read/write"
		case m.read:
			m.file.Access = "read"
		case m.write:
			m.file.Access = "write"
		case m.execute:
			m.file.Access = "execute"
		default:
			m.file.Access = "none"
		}
		p.Files = append(p.Files, m.file)
	}
	return nil
}

func mappingFields(line string) ([]string, string) {
	var fields []string
	for len(fields) < 5 {
		line = strings.TrimLeft(line, " \t")
		end := strings.IndexAny(line, " \t")
		if end < 0 {
			if line != "" {
				fields = append(fields, line)
			}
			return fields, ""
		}
		fields = append(fields, line[:end])
		line = line[end:]
	}
	return fields, strings.TrimLeft(line, " \t")
}
