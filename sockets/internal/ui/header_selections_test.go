package ui

import (
	"strings"
	"testing"

	"sockets/internal/discovery"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestFilteredHeaderStarsOpenTheirSelectionSections(t *testing.T) {
	for _, light := range []bool{false, true} {
		v := newView(false, "", light)
		v.snapshot.Sockets = []discovery.Socket{fixture(), {Protocol: "udp", State: "BOUND", Type: "DGRAM", UID: "1000", Inode: 99}}
		v.selections = selections{{"unix": "unix"}, {"LISTEN": "LISTEN"}, {"name:alice": "alice"}, {"STREAM": "STREAM"}}
		v.render("")
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		defer screen.Fini()
		screen.SetSize(400, 30)
		v.table.SetRect(0, 0, 400, 30)
		for display, column := range v.columns {
			if strings.Contains(v.table.GetCell(0, display).Text, "*") != v.columnLimited(column) {
				t.Errorf("wrong filter indicator for column %s", headers[column])
			}
		}
		click := func(column int, star bool) {
			t.Helper()
			// Include horizontally scrolled headers in the hit-testing check.
			display := v.displayColumn(column)
			v.table.SetOffset(0, display)
			v.table.Draw(screen)
			x, y, _ := v.table.GetCell(0, display).GetLastPosition()
			if star {
				x += tview.TaggedStringWidth(headers[column])
				r, _, _, _ := screen.GetContent(x, y)
				if r != '*' {
					t.Fatalf("%s filter star not rendered at hit target", headers[column])
				}
			}
			v.table.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone), func(p tview.Primitive) { v.app.SetFocus(p) })
		}
		for category, column := range []int{0, 2, 6, 7} {
			sortBy, reverse := v.sortBy, v.reverse
			click(column, true)
			if v.selectionPopup == nil || v.selectionPopup.category != category {
				t.Fatalf("%s star did not open its selection section", headers[column])
			}
			if v.sortBy != sortBy || v.reverse != reverse {
				t.Fatal("clicking star changed sort")
			}
			v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone))
			if !v.columnLimited(column) {
				t.Fatal("canceling selection removed filter marker")
			}
			click(column, false)
			if v.selectionPopup != nil || v.sortBy != column {
				t.Fatal("header label stopped sorting independently of star")
			}
			click(column, true)
			v.selectionPopup.setCategory(true)
			v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
			if v.columnLimited(column) || strings.Contains(v.table.GetCell(0, v.displayColumn(column)).Text, "*") {
				t.Fatal("clearing group restriction did not remove its star")
			}
		}
	}
}

func TestTruncatedHeaderEllipsisDoesNotOpenSelections(t *testing.T) {
	v := newView(false, "", false)
	v.snapshot.Sockets = []discovery.Socket{fixture()}
	v.selections[0] = map[string]string{"unix": "unix"}
	v.render("")
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(20, 12)
	v.table.SetRect(0, 0, 8, 12)
	v.table.Draw(screen)
	x, y, width := v.table.GetCell(0, 0).GetLastPosition()
	v.table.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x+width-1, y, tcell.ButtonNone, tcell.ModNone), func(p tview.Primitive) { v.app.SetFocus(p) })
	if v.selectionPopup != nil {
		t.Fatal("ellipsis was mistaken for hidden filter star")
	}
}
