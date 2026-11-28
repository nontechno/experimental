//go:build linux

package discovery

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func init() {
	if len(os.Args) != 2 || os.Args[1] != "--test-replaced-helper-image" {
		return
	}
	if err := checkReplacedHelperImage(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}
func checkReplacedHelperImage() error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	replacement := path + ".replacement"
	// A substituted executable must never be invoked, even after an upgrade
	// atomically replaces the original pathname.
	if err := os.WriteFile(replacement, []byte("#!/bin/sh\nexit 99\n"), 0700); err != nil {
		return err
	}
	if err := os.Rename(replacement, path); err != nil {
		return err
	}
	namespace, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	dump, err := scanNamespaceHelper(ctx, namespaceTarget{id: namespace, refs: []string{"/proc/self/ns/net"}}, false, true)
	if err != nil {
		return fmt.Errorf("helper after pathname replacement: %w", err)
	}
	if dump.Namespace != namespace {
		return fmt.Errorf("helper scanned wrong namespace")
	}
	return nil
}
func TestNamespaceHelperUsesRunningImageAfterReplacement(t *testing.T) {
	source, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	path := filepath.Join(t.TempDir(), "probe")
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, path, "--test-replaced-helper-image").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
}
