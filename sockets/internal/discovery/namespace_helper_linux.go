//go:build linux

package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func init() { RunNamespaceHelper() }

const namespaceHelperFlag = "--internal-netns-scan"

// RunNamespaceHelper handles only the private re-exec protocol. Call before
// parsing public CLI flags. Namespace transitions happen in a child process on
// a locked thread; no goroutine in the TUI process ever changes namespaces.
func RunNamespaceHelper() {
	if len(os.Args) != 4 || os.Args[1] != namespaceHelperFlag {
		return
	}
	watchdog := time.AfterFunc(3*time.Second, func() { os.Exit(124) })
	defer watchdog.Stop()
	runtime.LockOSThread()
	result := func() namespaceDump {
		kind, err := unix.IoctlRetInt(3, unix.NS_GET_NSTYPE)
		if err != nil || kind != unix.CLONE_NEWNET {
			return namespaceDump{Error: "FD 3 is not an accessible network namespace"}
		}
		var stat unix.Stat_t
		if err := unix.Fstat(3, &stat); err != nil {
			return namespaceDump{Error: err.Error()}
		}
		id := fmt.Sprintf("net:[%d]", stat.Ino)
		own, _ := os.Readlink("/proc/thread-self/ns/net")
		if id != own {
			if err := unix.Setns(3, unix.CLONE_NEWNET); err != nil {
				return namespaceDump{Error: "enter network namespace: " + err.Error()}
			}
		}
		all, err := strconv.ParseBool(os.Args[3])
		if err != nil {
			return namespaceDump{Error: err.Error()}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		dump := namespaceDump{Namespace: id, Sockets: []Socket{}, Protocols: []string{}, Warnings: []string{}}
		if os.Args[2] == "all" {
			dump = readSocketTables(ctx, "/proc/thread-self/net", all, false)
			dump.Namespace = id
		}
		appendUnixDiagnostics(ctx, &dump, all)
		// Both /proc/thread-self/net and the netlink socket refer to this
		// locked thread's namespace, even though the runtime has other threads.
		sockets, err := scanVSock(ctx, all)
		if err != nil {
			dump.Warnings = append(dump.Warnings, "vsock discovery unavailable: "+err.Error())
		} else {
			dump.Sockets = append(dump.Sockets, sockets...)
			dump.Protocols = append(dump.Protocols, "vsock")
		}
		return dump
	}()
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func scanNamespaceHelper(ctx context.Context, target namespaceTarget, all, includeTables bool) (namespaceDump, error) {
	var lastErr error
	for _, ref := range target.refs {
		file, err := os.Open(ref)
		if err != nil {
			lastErr = err
			continue
		}
		var stat unix.Stat_t
		err = unix.Fstat(int(file.Fd()), &stat)
		if err != nil || fmt.Sprintf("net:[%d]", stat.Ino) != target.id {
			file.Close()
			lastErr = fmt.Errorf("namespace reference disappeared or changed")
			continue
		}
		mode := "vsock"
		if includeTables {
			mode = "all"
		}
		helperCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		command := exec.CommandContext(helperCtx, "/proc/self/exe", namespaceHelperFlag, mode, strconv.FormatBool(all))
		command.ExtraFiles = []*os.File{file}
		command.WaitDelay = 100 * time.Millisecond
		command.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
		runtime.LockOSThread()
		output, runErr := command.Output()
		runtime.UnlockOSThread()
		file.Close()
		cancel()
		if runErr != nil {
			return namespaceDump{}, fmt.Errorf("namespace helper: %w", runErr)
		}
		var dump namespaceDump
		if err := json.Unmarshal(output, &dump); err != nil {
			return dump, fmt.Errorf("namespace helper response: %w", err)
		}
		if dump.Error != "" {
			return dump, fmt.Errorf("%s", dump.Error)
		}
		if dump.Namespace != target.id {
			return dump, fmt.Errorf("namespace helper returned a different namespace")
		}
		return dump, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no accessible namespace handle")
	}
	return namespaceDump{}, lastErr
}
