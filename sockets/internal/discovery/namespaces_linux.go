//go:build linux

package discovery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

type namespaceSource struct{ path, ref string }
type namespaceTarget struct {
	id      string
	names   []string
	sources []namespaceSource
	refs    []string
}

func isNetworkNamespace(id string) bool {
	return strings.HasPrefix(id, "net:[") && strings.HasSuffix(id, "]")
}

// Process and thread links, open namespace FDs, and nsfs mounts cover visible
// namespaces including those which no longer have a member process.
func findNamespaces(ctx context.Context, proc, current string, warnings *[]string) ([]namespaceTarget, error) {
	targets := map[string]*namespaceTarget{}
	add := func(id, ref, netDir, name string) {
		target := targets[id]
		if target == nil {
			target = &namespaceTarget{id: id}
			targets[id] = target
		}
		if ref != "" {
			target.refs = appendUnique(target.refs, ref)
		}
		if netDir != "" {
			target.sources = append(target.sources, namespaceSource{netDir, ref})
		}
		if name != "" {
			target.names = appendUnique(target.names, name)
		}
	}
	add(current, filepath.Join(proc, "self/ns/net"), filepath.Join(proc, "net"), "")
	entries, err := readDirectory(proc)
	if err != nil {
		return nil, err
	}
	denied := 0
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if pid, err := strconv.Atoi(entry.Name()); err != nil || pid <= 0 {
			continue
		}
		base := filepath.Join(proc, entry.Name())
		ref := filepath.Join(base, "ns/net")
		if id, err := os.Readlink(ref); err == nil && isNetworkNamespace(id) {
			add(id, ref, filepath.Join(base, "net"), "")
		} else if os.IsPermission(err) {
			denied++
		}
		if threads, err := readDirectory(filepath.Join(base, "task")); err == nil {
			for _, thread := range threads {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				// The leader was already examined above.
				if thread.Name() == entry.Name() {
					continue
				}
				threadBase := filepath.Join(base, "task", thread.Name())
				ref := filepath.Join(threadBase, "ns/net")
				if id, err := os.Readlink(ref); err == nil && isNetworkNamespace(id) {
					add(id, ref, filepath.Join(threadBase, "net"), "")
				} else if os.IsPermission(err) {
					denied++
				}
			}
		} else if os.IsPermission(err) {
			denied++
		} else if errors.Is(err, errMetadataLimit) {
			*warnings = append(*warnings, err.Error())
		}
		if fds, err := readDirectory(filepath.Join(base, "fd")); err == nil {
			for _, fd := range fds {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				ref := filepath.Join(base, "fd", fd.Name())
				if id, err := os.Readlink(ref); err == nil && isNetworkNamespace(id) {
					add(id, ref, "", "")
				}
			}
		} else if errors.Is(err, errMetadataLimit) {
			*warnings = append(*warnings, err.Error())
		}
	}
	if denied > 0 {
		*warnings = append(*warnings, fmt.Sprintf("cannot inspect %d process/thread namespace paths; network namespace discovery may be incomplete", denied))
	}
	if proc == "/proc" {
		// Mountinfo includes arbitrary nsfs bind mounts, not just ip-netns's
		// conventional /run/netns location. Only network namespaces are added.
		paths := map[string]bool{}
		if data, err := readMetadata(filepath.Join(proc, "self/mountinfo")); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				left, right, ok := strings.Cut(line, " - ")
				if !ok {
					continue
				}
				fields := strings.Fields(left)
				if len(fields) > 4 && strings.HasPrefix(right, "nsfs ") {
					paths[unescapeMountPath(fields[4])] = true
				}
			}
		} else {
			*warnings = append(*warnings, "cannot discover mounted network namespaces: "+err.Error())
		}
		for _, dir := range []string{"/run/netns", "/var/run/netns", "/run/docker/netns", "/var/run/docker/netns"} {
			if entries, err := readDirectory(dir); err == nil {
				for _, entry := range entries {
					paths[filepath.Join(dir, entry.Name())] = true
				}
			} else if !os.IsNotExist(err) {
				*warnings = append(*warnings, "namespace directory "+dir+": "+err.Error())
			}
		}
		mounts := make([]string, 0, len(paths))
		for path := range paths {
			mounts = append(mounts, path)
		}
		sort.Strings(mounts)
		for _, path := range mounts {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				*warnings = append(*warnings, "namespace mount "+path+": "+err.Error())
				continue
			}
			kind, err := unix.IoctlRetInt(int(file.Fd()), unix.NS_GET_NSTYPE)
			if err == nil && kind == unix.CLONE_NEWNET {
				var stat unix.Stat_t
				if err := unix.Fstat(int(file.Fd()), &stat); err == nil {
					add(fmt.Sprintf("net:[%d]", stat.Ino), path, "", path)
				}
			} else if os.IsPermission(err) {
				*warnings = append(*warnings, "namespace mount "+path+": "+err.Error())
			}
			file.Close()
		}
	}
	result := make([]namespaceTarget, 0, len(targets))
	for _, target := range targets {
		sort.Strings(target.names)
		result = append(result, *target)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].id < result[j].id })
	return result, nil
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func unescapeMountPath(path string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(path)
}

func scanNamespace(ctx context.Context, proc string, target namespaceTarget, current string, all bool) namespaceDump {
	var result namespaceDump
	for _, source := range target.sources {
		if ctx.Err() != nil {
			return result
		}
		if target.id != "unknown" {
			id, err := os.Readlink(source.ref)
			if err != nil || id != target.id {
				continue
			}
		}
		dump := readSocketTables(ctx, source.path, all, proc != "/proc")
		// A process may exit or change namespaces during the scan. Try the
		// next representative instead of mislabeling its successor's sockets.
		if target.id != "unknown" {
			id, err := os.Readlink(source.ref)
			if err != nil || id != target.id {
				continue
			}
		}
		result = dump
		if len(dump.Protocols) > 0 {
			break
		}
	}
	if proc != "/proc" {
		if len(result.Protocols) == 0 && len(result.Warnings) == 0 {
			result.Warnings = append(result.Warnings, "socket tables unavailable (namespace has no readable representative)")
		}
		return result
	}
	if target.id == current {
		appendUnixDiagnostics(ctx, &result, all)
		sockets, err := scanVSock(ctx, all)
		if err != nil {
			result.Warnings = append(result.Warnings, "vsock discovery unavailable: "+err.Error())
		} else {
			result.Sockets = append(result.Sockets, sockets...)
			result.Protocols = append(result.Protocols, "vsock")
		}
		return result
	}
	includeTables := len(result.Protocols) == 0
	dump, err := scanNamespaceHelper(ctx, target, all, includeTables)
	if err != nil {
		kind := "Unix socket diagnostics and vsock"
		if includeTables {
			kind = "socket tables, Unix diagnostics and vsock"
		}
		result.Warnings = append(result.Warnings, kind+" unavailable: "+err.Error())
		return result
	}
	if includeTables {
		return dump
	}
	result.Sockets = append(result.Sockets, dump.Sockets...)
	result.Protocols = append(result.Protocols, dump.Protocols...)
	result.Warnings = append(result.Warnings, dump.Warnings...)
	return result
}
