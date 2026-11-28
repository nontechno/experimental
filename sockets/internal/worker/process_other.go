//go:build !linux

package worker

import (
	"os"
	"os/exec"
)

func executablePath() string  { path, _ := os.Executable(); return path }
func configure(cmd *exec.Cmd) {}
