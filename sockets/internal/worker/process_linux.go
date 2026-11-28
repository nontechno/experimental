//go:build linux

package worker

import (
	"os/exec"
	"syscall"
)

// Reuse the running image; never search PATH or a writable working directory.
func executablePath() string { return "/proc/self/exe" }
func configure(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
