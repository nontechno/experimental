package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"sockets/internal/discovery"
)

func TestAppRuntimeImageAndReportShortcut(t *testing.T) {
	for _, light := range []bool{false, true} {
		v := newView(false, "", light)
		s := resourceFixture()
		p := s.Owners[0].Process
		p.Sockets[0].Socket.State = "ESTABLISHED"
		p.PPID = 55
		p.Parent = &discovery.ParentProcess{PID: 55, Name: "parent [red]", Executable: "/usr/bin/supervisor", Arguments: []string{"supervisor", "--config", "/path with spaces"}, User: "root", State: "S (sleeping)", CWD: "/work", Root: "/"}
		uptime, cpu, average := 60.0, 25.0, 12.0
		rss := uint64(8 << 20)
		p.Runtime = &discovery.RuntimeInfo{StatAvailable: true, CollectedAt: time.Now(), UptimeSeconds: &uptime, CPUPercent: &cpu, CPUAveragePercent: &average, CPUSampleSeconds: 2, RSSBytes: &rss, Threads: 3}
		p.Image = &discovery.ImageInfo{Format: "ELF", GoVersion: "go1.test", MainModule: "example/app", Findings: []discovery.ImageFinding{{Language: "Go", Confidence: "confirmed build metadata", Evidence: []string{"embedded Go build information"}}}}
		v.snapshot = discovery.Snapshot{Time: time.Now(), Namespace: "net:[1]", Sockets: []discovery.Socket{s}}
		v.render("")
		text := v.detail.GetText(true)
		for _, value := range []string{"Press s to save app details as a Markdown report", "Parent process (PPID app)", "parent [red]", "/usr/bin/supervisor", `"/path with spaces"`, "Runtime", "Uptime: 1m0s", "25.00%", "8.0 MiB", "Executable image", "go1.test", "not app version", "Application version: not embedded"} {
			if !strings.Contains(text, value) {
				t.Errorf("missing app info %q", value)
			}
		}
		input := v.app.GetInputCapture()
		input(tcell.NewEventKey(tcell.KeyRune, 's', tcell.ModNone))
		if v.reportPopup != nil || v.sortBy == 0 {
			t.Fatal("main list s stopped cycling sort")
		}
		v.app.SetFocus(v.detail)
		input(tcell.NewEventKey(tcell.KeyRune, 's', tcell.ModNone))
		if v.reportPopup == nil {
			t.Fatal("s in app details did not open report saving")
		}
		dialog := v.reportPopup
		path := filepath.Join(t.TempDir(), "report.md")
		dialog.path.SetText(path)
		// A refresh while choosing the filename must not switch the app being exported.
		newSocket := fixture()
		newSocket.Owners[0].Process.PID = 999
		v.snapshot.Sockets = []discovery.Socket{newSocket}
		v.render("")
		if dialog.payload.Socket.Owners[0].Process.PID != 123 {
			t.Fatal("report changed apps while save dialog was open")
		}
		input(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		waitForSave(t, v)
		if v.reportPopup != nil || v.savedReport != path || v.app.GetFocus() != v.detail {
			t.Fatal("save did not close/restore detail focus")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{"# Application report", "PID 123", "### Parent process (PPID app)", "/usr/bin/supervisor", "/path with spaces", "go1.test", "ESTABLISHED", "zebra", "Complete collected data"} {
			if !strings.Contains(string(data), value) {
				t.Errorf("report missing %s", value)
			}
		}
		// Existing reports survive a repeated save attempt.
		v.openReport(v.detailDocument)
		v.reportPopup.path.SetText(path)
		input(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		waitForSave(t, v)
		if v.reportPopup == nil || !strings.Contains(v.reportPopup.message.GetText(false), "Could not save") {
			t.Fatal("file collision was not shown")
		}
		input(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
		// The fullscreen view has the same shortcut and a cancellable dialog.
		input(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		input(tcell.NewEventKey(tcell.KeyRune, 's', tcell.ModNone))
		if v.reportPopup == nil {
			t.Fatal("fullscreen s did not open report dialog")
		}
		input(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
		if !v.pages.HasPage("overlay") {
			t.Fatal("canceling save closed app details")
		}
	}
}

func waitForSave(t *testing.T, v *view) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for v.reportPopup != nil && v.reportPopup.saving {
		select {
		case update := <-v.updates:
			update()
		case <-deadline.C:
			t.Fatal("report save did not finish")
		}
	}
}
