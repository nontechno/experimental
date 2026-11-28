//go:build linux

package report

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func publishReport(file *os.File, path string) error {
	// Link the open inode, not the temporary pathname: another user with write
	// access to the directory must not be able to substitute a symlink/file.
	// /proc/self/fd avoids AT_EMPTY_PATH's capability requirement for non-root.
	source := fmt.Sprintf("/proc/self/fd/%d", file.Fd())
	return unix.Linkat(unix.AT_FDCWD, source, unix.AT_FDCWD, path, unix.AT_SYMLINK_FOLLOW)
}
