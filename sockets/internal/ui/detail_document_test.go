package ui

import (
	"fmt"
	"strings"
	"testing"

	"sockets/internal/discovery"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func resourceFixture() discovery.Socket {
	s := fixture()
	p := s.Owners[0].Process
	p.Sockets = []discovery.ProcessSocket{
		{FDs: []int{10}, Socket: discovery.Socket{Protocol: "tcp", Type: "STREAM", State: "LISTEN", Local: "/zebra/" + strings.Repeat("long", 30), Inode: 10}},
		{FDs: []int{2}, Socket: discovery.Socket{Protocol: "udp", Type: "DGRAM", State: "BOUND", Local: "/alpha/界[red]", Inode: 2}},
	}
	a, b := 10, 2
	large, small := int64(10), int64(2)
	p.Files = []discovery.ProcessFile{
		{FD: &a, Source: "fd", Name: "zebra", Path: "/tmp/zebra", Size: &large, Flags: "010", Inode: 10},
		{FD: &b, Source: "fd", Name: "alpha", Path: "/tmp/alpha/" + strings.Repeat("wide", 30), Size: &small, Flags: "02", Inode: 2},
	}
	return s
}

func tableLayout(t *testing.T, d *detailDocument, id string) resourceTableLayout {
	t.Helper()
	for _, table := range d.tables {
		if table.id == id {
			return table
		}
	}
	t.Fatalf("missing resource table %s", id)
	return resourceTableLayout{}
}

func resourceDataLines(t *testing.T, d *detailDocument, id string) []string {
	t.Helper()
	table := tableLayout(t, d, id)
	lines := strings.Split(d.view.GetText(true), "\n")
	return lines[table.header+1 : table.last+1]
}

func clickResourceHeader(t *testing.T, d *detailDocument, screen tcell.Screen, id string, column int) {
	t.Helper()
	table := tableLayout(t, d, id)
	// Put the requested header column on screen without altering table pan.
	left, top, _, _ := d.view.GetInnerRect()
	globalColumn := max(0, table.starts[column])
	d.view.ScrollTo(table.header, globalColumn)
	d.view.Draw(screen)
	rowOffset, columnOffset := d.view.GetScrollOffset()
	x := left + 1 + table.starts[column] - columnOffset
	y := top + table.header - rowOffset
	r, _, _, _ := screen.GetContent(x, y)
	if r == ' ' || r == 0 {
		t.Fatalf("header hit target is not visible for %s column %d at %d,%d", id, column, x, y)
	}
	d.view.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone), func(p tview.Primitive) {})
}

func TestDetailTableHeaderSortingAndScrolling(t *testing.T) {
	for _, light := range []bool{false, true} {
		t.Run(fmt.Sprint("light=", light), func(t *testing.T) {
			v := newView(false, "", light)
			s := resourceFixture()
			v.snapshot.Sockets = []discovery.Socket{s}
			v.render("")
			d := v.detailDocument
			screen := tcell.NewSimulationScreen("UTF-8")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(100, 30)
			v.detail.SetRect(0, 0, 100, 30)
			for _, test := range []struct {
				id            string
				column        int
				first, second string
			}{{"123/sockets", 9, "/alpha/", "/zebra/"}, {"123/files", 6, "alpha", "zebra"}} {
				clickResourceHeader(t, d, screen, test.id, test.column)
				state := d.states[test.id]
				if state.column != test.column || state.descending {
					t.Fatal("new resource sort must start ascending")
				}
				rows := resourceDataLines(t, d, test.id)
				if !strings.Contains(rows[0], test.first) || !strings.Contains(rows[1], test.second) {
					t.Fatalf("numeric ascending order incorrect: %v", rows)
				}
				header := strings.Split(d.view.GetText(true), "\n")[tableLayout(t, d, test.id).header]
				if !strings.Contains(header, "▲") {
					t.Fatal("ascending indicator missing")
				}
				clickResourceHeader(t, d, screen, test.id, test.column)
				rows = resourceDataLines(t, d, test.id)
				if !strings.Contains(rows[0], test.second) || !d.states[test.id].descending {
					t.Fatalf("descending order incorrect: %v", rows)
				}
			}
			// Pan the whole view without rewriting either table's contents.
			v.detail.ScrollTo(tableLayout(t, d, "123/sockets").header, 0)
			v.detail.Draw(screen)
			beforeRow, beforeColumn := v.detail.GetScrollOffset()
			beforeText := v.detail.GetText(false)
			v.detail.InputHandler()(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone), func(p tview.Primitive) {})
			afterRow, afterColumn := v.detail.GetScrollOffset()
			if afterRow != beforeRow || afterColumn != beforeColumn+8 || v.detail.GetText(false) != beforeText {
				t.Fatal("whole-view pan changed rows or document")
			}
			// Hit-test a header after table and whole-pane horizontal scrolling.
			clickResourceHeader(t, d, screen, "123/sockets", 5)
			if d.states["123/sockets"].column != 5 {
				t.Fatal("scrolled Local / Path header click sorted wrong column")
			}
			if !strings.Contains(d.view.GetText(true), "Executable:") {
				t.Fatal("resource sorting lost metadata")
			}
			// The same pane offset is used for mouse scrolling over files.
			files := tableLayout(t, d, "123/files")
			v.detail.ScrollTo(files.header, 0)
			v.detail.Draw(screen)
			left, top, _, _ := v.detail.GetInnerRect()
			rowOffset, _ := v.detail.GetScrollOffset()
			v.detail.MouseHandler()(tview.MouseScrollRight, tcell.NewEventMouse(left+2, top+files.header-rowOffset, tcell.WheelRight, tcell.ModNone), func(p tview.Primitive) {})
			if _, column := v.detail.GetScrollOffset(); column != 8 {
				t.Fatal("wheel did not pan whole view")
			}
			// Source snapshots remain immutable.
			if s.Owners[0].Process.Files[0].Name != "zebra" || s.Owners[0].Process.Sockets[0].FDs[0] != 10 {
				t.Fatal("sorting mutated the discovery snapshot")
			}
			v.app.SetFocus(v.detail)
			beforeRow, beforeColumn = v.detail.GetScrollOffset()
			column, descending := d.states["123/sockets"].column, d.states["123/sockets"].descending
			v.render(v.selectedKey())
			afterRow, afterColumn = v.detail.GetScrollOffset()
			if beforeRow != afterRow || beforeColumn != afterColumn || d.states["123/sockets"].column != column || d.states["123/sockets"].descending != descending {
				t.Fatal("refresh reset detail sort or scroll position")
			}
		})
	}
}

func TestResourceTextColumnsSortOnHeaderClicks(t *testing.T) {
	v := newView(false, "", false)
	v.snapshot.Sockets = []discovery.Socket{resourceFixture()}
	v.render("")
	d := v.detailDocument
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(90, 30)
	v.detail.SetRect(0, 0, 90, 30)
	for _, tc := range []struct {
		id     string
		column int
		first  string
	}{{"123/sockets", 1, "/zebra/"}, {"123/sockets", 2, "/alpha/"}, {"123/sockets", 3, "/alpha/"}, {"123/sockets", 5, "/alpha/"}, {"123/files", 1, "alpha"}, {"123/files", 10, "/tmp/alpha/"}} {
		clickResourceHeader(t, d, screen, tc.id, tc.column)
		if !strings.Contains(resourceDataLines(t, d, tc.id)[0], tc.first) {
			t.Fatalf("%s column %d did not sort text ascending", tc.id, tc.column)
		}
	}
	v.detail.ScrollTo(0, 0)
	v.detail.Draw(screen)
	left, top, _, _ := v.detail.GetInnerRect()
	consumed, _ := v.detail.MouseHandler()(tview.MouseScrollRight, tcell.NewEventMouse(left+2, top, tcell.WheelRight, tcell.ModNone), func(p tview.Primitive) {})
	_, column := v.detail.GetScrollOffset()
	if !consumed || column == 0 {
		t.Fatal("horizontal wheel over detail metadata did not pan/consume event")
	}
}

func TestResourceTableNumericAndUnicodeHelpers(t *testing.T) {
	rows := [][]string{{"10", "010"}, {"2", "02"}, {"mmap", "—"}}
	for column, base := range map[int]int{0: 10, 1: 8} {
		got := sortedResourceRows(rows, &resourceTableState{column: column}, map[int]int{column: base})
		if got[0][0] != "2" || got[1][0] != "10" {
			t.Fatalf("numeric sort is lexical: %v", got)
		}
	}
	if strings.ContainsAny(plainTableCell("x\n\t\u2028y"), "\n\t\u2028") {
		t.Fatal("control characters broke resource table row layout")
	}
}

func TestFullDetailOverlayHasInteractiveResourceTables(t *testing.T) {
	v := newView(false, "", false)
	v.snapshot.Sockets = []discovery.Socket{resourceFixture()}
	v.render("")
	v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	_, page := v.pages.GetFrontPage()
	text := page.(*tview.TextView)
	if text.GetMouseCapture() == nil || text.GetInputCapture() == nil {
		t.Fatal("fullscreen resources are not interactive")
	}
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(160, 60)
	text.SetRect(0, 0, 160, 60)
	text.Draw(screen)
	lines := strings.Split(text.GetText(true), "\n")
	header := -1
	for i, line := range lines {
		if strings.Contains(line, "FD/SOURCE") {
			header = i
			break
		}
	}
	if header < 0 {
		t.Fatal("file table header missing")
	}
	text.ScrollTo(header, 0)
	text.Draw(screen)
	left, top, _, _ := text.GetInnerRect()
	row, _ := text.GetScrollOffset()
	// FD/SOURCE is initially ascending: clicking its header reverses 2,10.
	text.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(left+1, top+header-row, tcell.ButtonNone, tcell.ModNone), func(p tview.Primitive) {})
	lines = strings.Split(text.GetText(true), "\n")
	if !strings.Contains(lines[header], "▼") || !strings.Contains(lines[header+1], "zebra") {
		t.Fatal("fullscreen file header click did not sort descending")
	}
}
