//go:build linux

package report

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPublishingDoesNotTrustReplacedTemporaryPath(t *testing.T) {
	dir := t.TempDir()
	f, err := os.CreateTemp(dir, ".sockets-report-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	defer os.Remove(f.Name())
	if _, err := f.WriteString("real report"); err != nil {
		t.Fatal(err)
	}
	attacker := filepath.Join(dir, "attacker")
	if err := os.WriteFile(attacker, []byte("substituted data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(f.Name()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(attacker, f.Name()); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(dir, "report.md")
	if err := publishReport(f, final); err == nil {
		data, err := os.ReadFile(final)
		if err != nil || string(data) != "real report" {
			t.Fatal("temporary-path substitution was published")
		}
	} else if _, statErr := os.Lstat(final); !os.IsNotExist(statErr) {
		t.Fatal("failed publication created a destination")
	}
}
