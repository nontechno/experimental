package ui

import (
	"strings"
	"testing"

	"sockets/internal/discovery"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestLocalIncludeExcludeMatching(t *testing.T) {
	for _, tc := range []struct {
		include, exclude, value string
		want                    bool
	}{
		{"", "", "anything", true},
		{"QUEUE", "", "/run/queue.sock", true},
		{"queue", "", "/run/other.sock", false},
		{"", "queue", "/run/QUEUE.sock", false},
		{"queue", ".bak", "/run/queue.sock.bak", false},
		{"queue", ".bak", "/run/queue.sock", true},
		{"queue", "queue", "/run/queue.sock", false},
		{":5432", "127.0.0.1", "0.0.0.0:5432", true},
	} {
		if got := (localFilter{tc.include, tc.exclude}).matches(tc.value); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}

func TestLocalFilterPopupApplyCancelResetAndHeaderStar(t *testing.T) {
	for _, light := range []bool{false, true} {
		v := newView(false, "", light)
		a := fixture()
		a.Local = "/run/queue.sock"
		b := a
		b.Inode = 43
		b.Local = "/run/queue.bak"
		c := a
		c.Inode = 44
		c.Local = "/run/other.sock"
		v.snapshot.Sockets = []discovery.Socket{a, b, c}
		v.render("")
		v.openSelections()
		d := v.selectionPopup
		d.include.SetText("QUEUE")
		d.exclude.SetText(".BAK")
		if len(v.visible) != 3 || v.local.active() {
			t.Fatal("draft Local filters changed live results")
		}
		v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		if len(v.visible) != 1 || v.visible[0].Inode != 42 || !strings.Contains(v.summary.GetText(true), "LIMITED") {
			t.Fatal("include/exclude filters were not applied")
		}
		column := v.displayColumn(5)
		if !strings.Contains(v.table.GetCell(0, column).Text, "LOCAL / PATH*") {
			t.Fatal("Local filter did not mark the column")
		}
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		screen.SetSize(200, 30)
		v.table.SetRect(0, 0, 200, 30)
		v.table.SetOffset(0, column)
		v.table.Draw(screen)
		x, y, _ := v.table.GetCell(0, column).GetLastPosition()
		x += tview.TaggedStringWidth(headers[5])
		v.table.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone), func(p tview.Primitive) { v.app.SetFocus(p) })
		d = v.selectionPopup
		if d == nil || v.app.GetFocus() != d.include || d.include.GetText() != "QUEUE" || d.exclude.GetText() != ".BAK" {
			t.Fatal("Local star did not open saved Include/Exclude fields")
		}
		d.include.SetText("other")
		v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
		if v.local.include != "QUEUE" || len(v.visible) != 1 {
			t.Fatal("Esc did not discard local draft")
		}
		v.openSelections()
		v.selectionPopup.reset()
		v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		if v.local.active() || len(v.visible) != 3 || v.columnLimited(5) {
			t.Fatal("Reset all did not clear local filters")
		}
		screen.Fini()
	}
}

func TestLocalFilterTextEntryAndFocus(t *testing.T) {
	v := newView(false, "", false)
	v.snapshot.Sockets = []discovery.Socket{fixture()}
	v.render("")
	v.openSelections()
	d := v.selectionPopup
	d.focusLocal()
	event := v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone))
	if event == nil || v.selectionPopup == nil {
		t.Fatal("typing q in a local text field canceled selection")
	}
	d.include.InputHandler()(event, func(p tview.Primitive) { v.app.SetFocus(p) })
	if d.include.GetText() != "q" {
		t.Fatal("local field did not accept q")
	}
	input := v.app.GetInputCapture()
	input(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if v.app.GetFocus() != d.exclude {
		t.Fatal("Tab did not move Include to Exclude")
	}
	input(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if !d.actions.HasFocus() {
		t.Fatal("Tab did not move Exclude to buttons")
	}
	input(tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone))
	if v.app.GetFocus() != d.exclude {
		t.Fatal("Shift-Tab did not return to Exclude")
	}
	input(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if v.local.active() {
		t.Fatal("Esc committed draft local text")
	}
}

func TestNamespaceColumnVisibilityAndStableSorting(t *testing.T) {
	v := newView(false, "", false)
	s := fixture()
	s.Namespace = "net:[1]"
	v.snapshot = discovery.Snapshot{Namespace: "net:[1]", Namespaces: []discovery.NetworkNamespace{{ID: "net:[1]"}}, Sockets: []discovery.Socket{s}}
	v.render("")
	if v.displayColumn(1) != -1 || v.table.GetColumnCount() != len(headers)-1 {
		t.Fatal("single namespace column was not hidden")
	}
	v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, 's', tcell.ModNone))
	if v.sortBy != 2 || !strings.Contains(v.table.GetCell(0, 1).Text, "STATE ▲") {
		t.Fatal("keyboard sort did not skip hidden namespace")
	}
	v.snapshot.Namespaces = append(v.snapshot.Namespaces, discovery.NetworkNamespace{ID: "net:[2]"})
	v.render(v.selectedKey())
	if v.displayColumn(1) != 1 || v.table.GetCell(0, 1).Text != "NAMESPACE" {
		t.Fatal("second namespace did not restore its column")
	}
	v.query = "@service"
	v.render(v.selectedKey())
	if v.displayColumn(1) != 1 {
		t.Fatal("filtering results hid an existing namespace")
	}
	v.sortColumn(1)
	v.snapshot.Namespaces = v.snapshot.Namespaces[:1]
	v.render(v.selectedKey())
	if v.displayColumn(1) != -1 || v.sortBy == 1 {
		t.Fatal("namespace disappearance left hidden sort active")
	}
}
