//go:build linux

package discovery

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

type pinnedResource struct {
	file   ProcessFile
	handle *os.File
	info   os.FileInfo
}

// O_PATH pins the inode without opening application data for reading, touching
// a device driver, or blocking on a FIFO. All calls stay inside the scan job.
func pinResource(path, source, expected string, earlier error) pinnedResource {
	p := pinnedResource{file: ProcessFile{Source: source, Path: unknownPath(expected), Kind: "unknown", Access: "unknown"}}
	if earlier != nil {
		p.file.Errors = append(p.file.Errors, "enumeration readlink: "+earlier.Error())
	}
	p.file.Name = resourceName(p.file.Path)
	handle, err := os.OpenFile(path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		p.file.Errors = append(p.file.Errors, "pin target: "+err.Error())
		return p
	}
	p.handle = handle
	target, err := os.Readlink(filepath.Join("/proc/self/fd", strconv.Itoa(int(handle.Fd()))))
	if err != nil {
		p.file.Errors = append(p.file.Errors, "pinned target: "+err.Error())
		return p
	}
	if expected != "" && target != expected {
		p.file.Errors = append(p.file.Errors, "target changed since enumeration; showing the pinned target")
	}
	p.file.Path = target
	p.file.Name = resourceName(target)
	p.file.Deleted = strings.HasSuffix(target, " (deleted)")
	info, err := handle.Stat()
	if err != nil {
		p.file.Errors = append(p.file.Errors, "pinned stat: "+err.Error())
		return p
	}
	p.info = info
	applyFileStat(info, &p.file)
	switch {
	case strings.HasPrefix(target, "pipe:["):
		p.file.Kind = "pipe"
	case strings.HasPrefix(target, "anon_inode:"):
		p.file.Kind = "anon_inode"
	case isNetworkNamespace(target):
		p.file.Kind = "namespace"
	}
	return p
}
func unknownPath(path string) string {
	if path == "" {
		return "(unavailable)"
	}
	return path
}

func readDescriptor(base string, record fdRecord) ProcessFile {
	n := record.fd
	path := filepath.Join(base, "fd", strconv.Itoa(n))
	p := pinResource(path, "fd", record.target, record.err)
	p.file.FD = &n
	if p.handle == nil {
		return p.file
	}
	defer p.handle.Close()
	if p.info == nil {
		return p.file
	}
	details := ProcessFile{Access: "unknown"}
	readFDInfo(filepath.Join(base, "fdinfo", strconv.Itoa(n)), &details)
	p.file.Errors = append(p.file.Errors, details.Errors...)
	// fdinfo is attached to a descriptor number, not our pinned handle. Accept
	// its flags/offset only if both inode and the final target still agree.
	after, err := os.Stat(path)
	target, linkErr := os.Readlink(path)
	if err != nil || linkErr != nil || !os.SameFile(p.info, after) || target != p.file.Path || details.Inode == 0 || details.Inode != p.file.Inode {
		p.file.Errors = append(p.file.Errors, "FD closed, changed, or could not be verified during collection; access, flags and offset are unavailable")
		return p.file
	}
	p.file.Access = details.Access
	p.file.Flags = details.Flags
	p.file.Position = details.Position
	p.file.MountID = details.MountID
	return p.file
}

func readReference(base, source, expected string) ProcessFile {
	p := pinResource(filepath.Join(base, source), source, expected, nil)
	if p.handle != nil {
		defer p.handle.Close()
	}
	p.file.Access = "n/a"
	if source == "exe" {
		p.file.Access = "execute"
	}
	return p.file
}

// Kept separate from the pinning logic so stat identity always comes from the
// handle; fdinfo never overwrites that identity.
func applyFileStat(info os.FileInfo, file *ProcessFile) {
	mode := info.Mode()
	file.Mode = mode.String()
	size := info.Size()
	file.Size = &size
	switch {
	case mode.IsRegular():
		file.Kind = "file"
	case mode.IsDir():
		file.Kind = "directory"
	case mode&os.ModeNamedPipe != 0:
		file.Kind = "pipe"
	case mode&os.ModeSocket != 0:
		file.Kind = "socket"
	case mode&os.ModeCharDevice != 0:
		file.Kind = "char device"
	case mode&os.ModeDevice != 0:
		file.Kind = "block device"
	default:
		file.Kind = "other"
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		file.Inode = stat.Ino
		file.Device = fmt.Sprintf("%x:%x", unix.Major(uint64(stat.Dev)), unix.Minor(uint64(stat.Dev)))
	}
}
