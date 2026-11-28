package report

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sockets/internal/discovery"
)

func fixtureReport() Report {
	seconds := 12.5
	rss := uint64(4096)
	fd := 7
	p := &discovery.Process{PID: 123, Name: "app|[name]\n<script>", Status: map[string]string{"State": "S (sleeping)"}, Namespaces: map[string]string{"net": "net:[1]"}, Cgroup: "text\n```\nmore", Runtime: &discovery.RuntimeInfo{UptimeSeconds: &seconds, RSSBytes: &rss}, Image: &discovery.ImageInfo{Format: "ELF", GoVersion: "go1.test", Findings: []discovery.ImageFinding{{Language: "Go", Confidence: "confirmed build metadata", Evidence: []string{"build info"}}}, BuildSettings: map[string]string{"vcs.revision": "abc123"}, Modules: []discovery.ImageModule{{Path: "example/app", Version: "v1.2.3"}}}, Files: []discovery.ProcessFile{{FD: &fd, Source: "fd", Name: "file|name", Path: "/tmp/file`name\nline", Access: "read/write"}}, Sockets: []discovery.ProcessSocket{{FDs: []int{3}, Socket: discovery.Socket{Protocol: "tcp", State: "ESTABLISHED", Local: "127.0.0.1:1234"}, Resolved: true}}}
	return Report{GeneratedAt: time.Unix(100, 0), Context: Context{CapturedAt: time.Unix(90, 0), Filters: "main state=LISTEN"}, Socket: discovery.Socket{Protocol: "tcp", State: "LISTEN", Owners: []discovery.Owner{{Process: p, FDs: []int{4}}}}}
}

func TestMarkdownContainsAllDataAndEscapesInput(t *testing.T) {
	r := fixtureReport()
	text, err := Markdown(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"# Application report", "### Runtime", "Executable image", "go1.test", "v1.2.3", "abc123", "ESTABLISHED", "read/write", "Complete collected data"} {
		if !strings.Contains(text, value) {
			t.Errorf("missing %s", value)
		}
	}
	if strings.Contains(text, "<script>") || !strings.Contains(text, `file\|name`) {
		t.Fatal("Markdown/HTML input was not escaped")
	}
	appendix := strings.SplitN(text, "## Complete collected data", 2)[1]
	lines := strings.Split(appendix, "\n")
	fence := ""
	var jsonLines []string
	for _, line := range lines {
		if fence == "" {
			if strings.HasPrefix(line, "```") && strings.HasSuffix(line, "json") {
				fence = strings.TrimSuffix(line, "json")
			}
			continue
		}
		if line == fence {
			break
		}
		jsonLines = append(jsonLines, line)
	}
	var decoded Report
	if err := json.Unmarshal([]byte(strings.Join(jsonLines, "\n")), &decoded); err != nil {
		t.Fatalf("complete report appendix is not JSON: %v", err)
	}
	if decoded.Socket.Owners[0].Process.Name != r.Socket.Owners[0].Process.Name || len(decoded.Socket.Owners[0].Process.Files) != 1 {
		t.Fatal("full collected data was lost")
	}
}

func TestSavePrivateAndNeverOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.md")
	got, err := Save(path, fixtureReport())
	if err != nil || got != path {
		t.Fatal(got, err)
	}
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if stat.Mode().Perm() != 0600 {
		t.Fatalf("report permissions %o", stat.Mode().Perm())
	}
	before, _ := os.ReadFile(path)
	if _, err := Save(path, fixtureReport()); !os.IsExist(err) {
		t.Fatal("existing report was not protected")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("existing report changed")
	}
}

func TestReportDoesNotFollowOrReplaceDestinationSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "existing")
	path := filepath.Join(dir, "report.md")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(path, fixtureReport()); !os.IsExist(err) {
		t.Fatalf("symlink was not protected: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "keep" {
		t.Fatal("symlink target changed")
	}
	temps, err := filepath.Glob(filepath.Join(dir, ".sockets-report-*.tmp"))
	if err != nil || len(temps) != 0 {
		t.Fatalf("temporary files left after ordinary failure: %v %v", temps, err)
	}
}

func TestCanceledSaveDoesNotCreateFiles(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := SaveContext(ctx, filepath.Join(dir, "report.md"), fixtureReport()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("canceled save created files: %v %v", entries, err)
	}
}
