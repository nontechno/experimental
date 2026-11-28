package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sockets/internal/discovery"

	"github.com/gdamore/tcell/v2"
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
		case result := <-v.reportPopup.results:
			v.reportPopup.finish(result)
		case update := <-v.updates:
			update()
		case <-deadline.C:
			t.Fatal("report save did not finish")
		}
	}
}

func TestReportCompletionSurvivesFullRefreshQueue(t *testing.T) {
	v := newView(false, "", false)
	v.snapshot.Sockets = []discovery.Socket{fixture()}
	v.render("")
	v.openReport(v.detailDocument)
	d := v.reportPopup
	path := filepath.Join(t.TempDir(), "report.md")
	d.path.SetText(path)
	for i := 0; i < cap(v.updates); i++ {
		v.updates <- func() {}
	}
	d.save()
	// Wait for the actual result, then put it back to emulate an event loop
	// that has been busy longer than the refresh queue's enqueue timeout.
	select {
	case result := <-d.results:
		if result.err != nil {
			t.Fatal(result.err)
		}
		d.results <- result
	case <-time.After(5 * time.Second):
		t.Fatal("report completion was blocked by refreshes")
	}
	if len(v.updates) != cap(v.updates) {
		t.Fatal("test queue did not stay full")
	}
	v.drainUpdates()
	if d.saving || v.reportPopup != nil || v.savedReport != path {
		t.Fatal("report completion was lost")
	}
}

func TestFailedReportCanRetryWithFullRefreshQueue(t *testing.T) {
	v := newView(false, "", false)
	v.snapshot.Sockets = []discovery.Socket{fixture()}
	v.render("")
	v.openReport(v.detailDocument)
	d := v.reportPopup
	path := filepath.Join(t.TempDir(), "exists.md")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	d.path.SetText(path)
	for i := 0; i < cap(v.updates); i++ {
		v.updates <- func() {}
	}
	d.save()
	select {
	case result := <-d.results:
		d.results <- result
	case <-time.After(5 * time.Second):
		t.Fatal("completion blocked")
	}
	v.drainUpdates()
	if d.saving || v.reportPopup != d || !strings.Contains(d.message.GetText(false), "Could not save") {
		t.Fatal("failed save remains stuck")
	}
	d.path.SetText(filepath.Join(t.TempDir(), "retry.md"))
	d.save()
	waitForSave(t, v)
	if v.reportPopup != nil {
		t.Fatal("retry did not finish")
	}
}

func TestReportSaveCompletesThroughEventLoop(t *testing.T) {
	v := newView(false, "", false)
	v.snapshot.Sockets = []discovery.Socket{fixture()}
	v.render("")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	v.ctx = ctx
	screen := tcell.NewSimulationScreen("UTF-8")
	v.app.SetScreen(screen)
	v.screen = screen
	ready, saved := make(chan struct{}), make(chan struct{})
	first, finished := true, false
	path := filepath.Join(t.TempDir(), "live.md")
	v.app.SetBeforeDrawFunc(func(tcell.Screen) bool {
		if first {
			first = false
			close(ready)
		}
		return false
	})
	v.app.SetAfterDrawFunc(func(tcell.Screen) {
		if !finished && v.savedReport == path {
			finished = true
			close(saved)
		}
	})
	stopped := make(chan error, 1)
	go func() { stopped <- v.app.Run() }()
	defer v.app.Stop()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("UI did not start")
	}
	if !v.post(ctx, func() { v.openReport(v.detailDocument); v.reportPopup.path.SetText(path); v.reportPopup.save() }) {
		t.Fatal("save request not accepted")
	}
	select {
	case <-saved:
	case <-ctx.Done():
		t.Fatal("save completion did not wake UI")
	}
	if err := screen.PostEvent(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone)); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("UI did not stop")
	}
	if v.reportPopup != nil {
		t.Fatal("completed save dialog remained open")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
