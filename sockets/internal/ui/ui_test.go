package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"sockets/internal/discovery"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func fixture() discovery.Socket {
	return discovery.Socket{Protocol: "unix", Type: "STREAM", State: "LISTEN", Local: "@service", Inode: 42, Owners: []discovery.Owner{{Process: &discovery.Process{PID: 123, Name: "[red]evil", User: "alice", Executable: "/usr/bin/worker", Arguments: []string{"worker", "--listen"}, Status: map[string]string{"VmRSS": "1024 kB"}}, FDs: []int{3}}}}
}

func TestMouseHeaderSorting(t *testing.T) {
	for _, light := range []bool{false, true} {
		t.Run(fmt.Sprint("light=", light), func(t *testing.T) {
			v := newView(false, "", light)
			a, b := fixture(), fixture()
			a.Inode = 10
			a.Namespace = "net:[20]"
			a.RXQueue = 10
			a.TXQueue = 10
			a.QueuesAvailable = true
			b.Inode = 2
			b.Namespace = "net:[10]"
			b.Local = "@another"
			b.RXQueue = 2
			b.TXQueue = 2
			b.QueuesAvailable = true
			b.Owners = []discovery.Owner{{Process: &discovery.Process{PID: 2, Name: "alpha", User: "bob"}}}
			v.snapshot.Sockets = []discovery.Socket{a, b}
			v.render("")
			selected := v.selectedKey()
			screen := tcell.NewSimulationScreen("UTF-8")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(400, 30)
			v.table.SetRect(0, 0, 400, 30)
			click := func(column int) {
				t.Helper()
				v.table.Draw(screen)
				x, y, w, _ := v.table.GetInnerRect()
				for pos := x; pos < x+w; pos++ {
					row, col := v.table.CellAt(pos, y)
					if row == 0 && col == column {
						v.table.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(pos, y, tcell.ButtonNone, tcell.ModNone), func(p tview.Primitive) { v.app.SetFocus(p) })
						return
					}
				}
				t.Fatalf("header %d not visible", column)
			}
			for column := range headers {
				if column == 0 {
					click(1)
				} // Select a different column before testing ascending.
				click(column)
				if v.sortBy != column || v.reverse || v.table.GetCell(0, column).Text != headers[column]+" ▲" {
					t.Fatalf("column %d: ascending sort or indicator missing", column)
				}
				if column == 3 || column == 9 || column == 10 || column == 11 {
					if v.visible[0].Inode != 2 {
						t.Errorf("column %d was not sorted numerically", column)
					}
				}
				click(column)
				if !v.reverse || v.table.GetCell(0, column).Text != headers[column]+" ▼" {
					t.Fatalf("column %d: descending sort or indicator missing", column)
				}
				if column == 3 || column == 9 || column == 10 || column == 11 {
					if v.visible[0].Inode != 10 {
						t.Errorf("column %d was not sorted numerically descending", column)
					}
				}
				if v.selectedKey() != selected {
					t.Fatal("header click changed selected socket")
				}
				for c := range headers {
					if c != column && strings.Contains(v.table.GetCell(0, c).Text, "▲") {
						t.Errorf("inactive header %d retained indicator", c)
					}
				}
			}
			// Keyboard sorting and mouse sorting share one state and indicator.
			v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, 'S', tcell.ModNone))
			if v.reverse || v.table.GetCell(0, v.sortBy).Text != headers[v.sortBy]+" ▲" {
				t.Error("keyboard reverse did not update header")
			}
		})
	}
}

func TestFocusedDetailsScrollSurvivesRefresh(t *testing.T) {
	v := newView(false, "", false)
	s := fixture()
	s.Owners[0].Process.Limits = strings.Repeat(strings.Repeat("x", 200)+"\n", 100)
	v.snapshot.Sockets = []discovery.Socket{s}
	v.render("")
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(160, 48)
	v.pages.SetRect(0, 0, 160, 48)
	v.pages.Draw(screen)
	v.app.SetFocus(v.detail)
	v.detail.SetWrap(false).ScrollTo(25, 5)
	v.pages.Draw(screen)
	row, col := v.detail.GetScrollOffset()
	if row == 0 || col == 0 {
		t.Fatalf("test did not scroll details: %d,%d", row, col)
	}
	for _, key := range []string{v.selectedKey(), ""} {
		v.snapshot.Time = time.Now()
		v.render(key)
		v.pages.Draw(screen)
		gotRow, gotCol := v.detail.GetScrollOffset()
		if gotRow != row || gotCol != col {
			t.Fatalf("refresh moved focused details from %d,%d to %d,%d", row, col, gotRow, gotCol)
		}
		if v.app.GetFocus() != v.detail {
			t.Fatal("refresh stole details focus")
		}
	}
}

func TestLightTheme(t *testing.T) {
	v := newView(false, "", true)
	s := fixture()
	s.Local = "[aqua]user data"
	v.snapshot.Sockets = []discovery.Socket{s}
	v.render("")
	if v.detail.GetBackgroundColor() != tcell.ColorWhite || v.table.GetBackgroundColor() != tcell.ColorWhite || v.filter.GetBackgroundColor() != tcell.ColorWhite {
		t.Fatal("light backgrounds not applied")
	}
	if !strings.Contains(v.detail.GetText(false), "[navy::b]") || !strings.Contains(v.detail.GetText(false), tview.Escape(s.Local)) {
		t.Fatal("light details colors or escaped process text incorrect")
	}
	v.overlay("help", v.colors.format(help))
	_, page := v.pages.GetFrontPage()
	if page.(*tview.TextView).GetBackgroundColor() != tcell.ColorWhite {
		t.Fatal("overlay not light themed")
	}
}

func TestRenderedFilterAndHeadingBackgrounds(t *testing.T) {
	for _, light := range []bool{false, true} {
		v := newView(false, "", light)
		v.snapshot.Sockets = []discovery.Socket{fixture()}
		v.render("")
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		screen.SetSize(160, 48)
		v.filter.SetRect(0, 0, 160, 1)
		v.table.SetRect(0, 2, 160, 10)
		v.detail.SetRect(0, 12, 160, 35)
		v.filter.Draw(screen)
		v.table.Draw(screen)
		v.detail.Draw(screen)
		v.paintSectionBackgrounds(screen)
		background := func(x, y int) tcell.Color {
			_, _, style, _ := screen.GetContent(x, y)
			_, bg, _ := style.Decompose()
			return bg
		}
		for x := 0; x < len(v.filter.GetLabel()); x++ {
			if background(x, 0) != v.colors.background {
				t.Fatalf("light=%v: filter label has wrong background at %d", light, x)
			}
		}
		x, y, width, _ := v.table.GetInnerRect()
		for col := x; col < x+width; col++ {
			if background(col, y) != v.colors.headingBackground {
				t.Fatalf("light=%v: table heading background ends before column %d", light, col)
			}
		}
		x, y, width, height := v.detail.GetInnerRect()
		found := false
		for row := y; row < y+height; row++ {
			if background(x, row) != v.colors.headingBackground {
				continue
			}
			found = true
			for col := x; col < x+width; col++ {
				if background(col, row) != v.colors.headingBackground {
					t.Fatalf("light=%v: section heading background ends before column %d", light, col)
				}
			}
		}
		// Consecutive section/table headings are valid; an ordinary body row
		// must still retain the pane background.
		if background(x+width-1, y+1) != v.colors.background {
			t.Fatal("heading background leaked onto body text")
		}
		if !found {
			t.Fatal("no rendered section heading found")
		}
		screen.Fini()
	}
}

func TestFilterAndEscaping(t *testing.T) {
	s := fixture()
	s.Namespace = "net:[123456]"
	for _, q := range []string{"ALICE", "123", "@service", "/usr/bin/worker", "--listen", "42", "net:[123456]"} {
		if !matches(s, q) {
			t.Errorf("filter %q failed", q)
		}
	}
	if matches(s, "not-present") {
		t.Fatal("unmatched query matched")
	}
	text := Details(s)
	if !strings.Contains(text, tview.Escape("[red]evil")) || !strings.Contains(text, "VmRSS") || !strings.Contains(strings.Join(strings.Fields(tview.NewTextView().SetDynamicColors(true).SetText(text).GetText(true)), " "), "1,024 kB") {
		t.Fatal(text)
	}
	if strings.Contains(safe("\x1b[2J\x00"), "\x1b") {
		t.Fatal("terminal escape not neutralized")
	}
}

func TestTUIWithSimulationScreen(t *testing.T) {
	v := newView(false, "", false)
	v.snapshot = discovery.Snapshot{Time: time.Now(), Namespace: "net:[1]", Sockets: []discovery.Socket{fixture()}}
	v.render("")
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	screen.SetSize(160, 48)
	v.app.SetScreen(screen)
	drawn := make(chan struct{}, 1)
	v.app.SetAfterDrawFunc(func(tcell.Screen) {
		select {
		case drawn <- struct{}{}:
		default:
		}
	})
	done := make(chan error, 1)
	go func() { done <- v.app.Run() }()
	select {
	case <-drawn:
	case <-time.After(3 * time.Second):
		v.app.Stop()
		t.Fatal("UI did not draw")
	}
	v.app.QueueUpdateDraw(func() {
		if v.table.GetRowCount() != 2 {
			t.Error("socket table not populated")
		}
		v.filter.SetText("alice")
		if len(v.visible) != 1 {
			t.Error("filter lost matching socket")
		}
		v.filter.SetText("absent")
		if len(v.visible) != 0 {
			t.Error("filter retained unmatched socket")
		}
		v.filter.SetText("")
		v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		if !v.pages.HasPage("overlay") {
			t.Error("details overlay not opened")
		}
		v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
		if v.pages.HasPage("overlay") {
			t.Error("overlay did not close")
		}
	})
	v.app.QueueUpdate(func() { v.app.Stop() })
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("UI did not stop")
	}
}
