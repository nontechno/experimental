package ui

import (
	"strings"
	"testing"

	"sockets/internal/discovery"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestApplicationResourceTablesIgnoreMainFilters(t *testing.T) {
	for _, light := range []bool{false, true} {
		v := newView(false, "service", light)
		s := fixture()
		p := s.Owners[0].Process
		p.Sockets = []discovery.ProcessSocket{
			{FDs: []int{3}, Socket: discovery.Socket{Protocol: "unix", Type: "STREAM", State: "LISTEN", Local: "@service", Inode: 42}, Resolved: true},
			{FDs: []int{8}, Socket: discovery.Socket{Protocol: "tcp", Type: "STREAM", State: "ESTABLISHED", Local: "127.0.0.1:54321", Remote: "127.0.0.1:80", Inode: 99}, Resolved: true},
		}
		fd := 7
		size := int64(12)
		position := int64(4)
		p.Files = []discovery.ProcessFile{{FD: &fd, Source: "fd", Name: "report [red]", Path: "/tmp/report [red]\nnext", Kind: "file", Access: "read/write", Flags: "0100002", Position: &position, Size: &size},
			{Source: "mmap", Name: "library.so", Path: "/lib/library.so", Kind: "mapped file", Access: "read", Mode: "r-xp", Regions: 2}}
		v.snapshot.Sockets = []discovery.Socket{s}
		v.selections = selections{{"unix": "unix"}, {"LISTEN": "LISTEN"}, {"name:alice": "alice"}, {"STREAM": "STREAM"}}
		v.local = localFilter{include: "@service", exclude: "127.0.0.1"}
		v.render("")
		if len(v.visible) != 1 {
			t.Fatal("test must retain only the selected listener")
		}
		text := v.detail.GetText(true)
		for _, want := range []string{"All application sockets", "ESTABLISHED", "127.0.0.1:54321", "Application files", "FD/SOURCE", "read/write", "report [red]", `\nnext`, "library.so", "r-xp"} {
			if !strings.Contains(text, want) {
				t.Errorf("resource details missing %q", want)
			}
		}
		if strings.Contains(text, "[red]\nnext") {
			t.Fatal("file path newline broke table row")
		}
		v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		name, page := v.pages.GetFrontPage()
		if name != "overlay" || !strings.Contains(page.(*tview.TextView).GetText(true), "127.0.0.1:54321") {
			t.Fatal("full detail view omitted unfiltered resource tables")
		}
	}
}
