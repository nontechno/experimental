//go:build !linux

package report

import "os"

func publishReport(file *os.File, path string) error { return os.Link(file.Name(), path) }
