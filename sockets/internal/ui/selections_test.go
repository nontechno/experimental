package ui

import (
	"strings"
	"testing"

	"sockets/internal/discovery"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestSelectionsCombineAndSurviveRefresh(t *testing.T) {
	v := newView(true, "", false)
	a := fixture()
	a.Protocol = "tcp"
	a.Owners[0].Process.Status["Uid"] = "1000 1000 1000 1000"
	b := discovery.Socket{Protocol: "udp", State: "BOUND", Type: "DGRAM", Local: "0.0.0.0:42", UID: "1000", Inode: 99}
	c := discovery.Socket{Protocol: "unix", State: "LISTEN", Type: "STREAM", Local: "@unknown", Inode: 100}
	v.snapshot.Sockets = []discovery.Socket{a, b, c}
	v.selections = selections{{"tcp": "tcp", "udp": "udp"}, {"LISTEN": "LISTEN"}, {"uid:1000": "alice (UID 1000)"}, {"STREAM": "STREAM"}}
	v.render("")
	if len(v.visible) != 1 || v.visible[0].Inode != a.Inode {
		t.Fatalf("combined selections: %+v", v.visible)
	}
	if !strings.Contains(v.summary.GetText(true), "LIMITED") || !strings.Contains(v.table.GetTitle(), "LIMITED") {
		t.Fatal("missing limited results indicator")
	}
	v.selections[1] = nil
	v.selections[3] = nil
	v.render("")
	if len(v.visible) != 2 {
		t.Fatal("UID-only owner did not match user selection")
	}
	v.query = "@service"
	v.render("")
	if len(v.visible) != 1 {
		t.Fatal("text did not combine with selections")
	}
	v.query = ""
	v.snapshot.Sockets = []discovery.Socket{c}
	v.render("")
	if len(v.visible) != 0 || !v.selections.active() {
		t.Fatal("refresh discarded selection")
	}
	v.openSelections()
	found := false
	for _, option := range v.selectionPopup.choices[2] {
		if option.key == "uid:1000" {
			found = true
		}
	}
	if found {
		t.Fatal("absent selected user was offered in popup")
	}
	v.selectionPopup.apply()
	if _, ok := v.selections[2]["uid:1000"]; !ok {
		t.Fatal("applying unchanged popup discarded hidden user restriction")
	}
	v.selections = selections{nil, nil, {"unknown": "(unknown owner)"}, nil}
	v.render("")
	if len(v.visible) != 1 {
		t.Fatal("unknown owner selection did not match")
	}
	v.selections = selections{map[string]string{}, nil, nil, nil}
	v.render("")
	if len(v.visible) != 0 || !strings.Contains(v.summary.GetText(true), "protocols=none") {
		t.Fatal("empty selection must show no results")
	}
	v.selections = selections{}
	v.render("")
	if len(v.visible) != 1 || strings.Contains(v.table.GetTitle(), "LIMITED") {
		t.Fatal("clearing selections did not restore unrestricted results")
	}
}

func TestSelectionPopupControlsAndThemes(t *testing.T) {
	for _, light := range []bool{false, true} {
		v := newView(false, "", light)
		v.snapshot.Sockets = []discovery.Socket{fixture(), {Protocol: "tcp", State: "LISTEN", Type: "STREAM", Local: "127.0.0.1:123", Inode: 99, UID: "1000"}}
		v.render("")
		v.app.SetFocus(v.detail)
		input := v.app.GetInputCapture()
		input(tcell.NewEventKey(tcell.KeyRune, 'f', tcell.ModNone))
		d := v.selectionPopup
		if d == nil || !v.pages.HasPage("selections") {
			t.Fatal("filter shortcut did not open popup")
		}
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		screen.SetSize(120, 40)
		v.pages.SetRect(0, 0, 120, 40)
		v.pages.Draw(screen)
		if d.table.GetBackgroundColor() != v.colors.background {
			t.Fatal("popup ignored theme")
		}
		for category, name := range selectionNames {
			if !strings.Contains(d.table.GetCell(d.firstRows[category]-1, 0).Text, name) {
				t.Fatalf("section %s is missing from the unified checkbox list", name)
			}
		}
		x, y, width, _ := d.table.GetInnerRect()
		for column := x; column < x+width; column++ {
			_, _, style, _ := screen.GetContent(column, y+1)
			foreground, background, _ := style.Decompose()
			if background == v.colors.background || foreground == background {
				t.Fatal("current checkbox row is not visibly highlighted across its width")
			}
		}
		d.setCategory(false)
		for row, item := range d.rows {
			if !item.heading && item.category == 0 && item.option.key == "unix" {
				d.table.Select(row, 0)
				input(tcell.NewEventKey(tcell.KeyRune, ' ', tcell.ModNone))
			}
		}
		if v.selections.active() {
			t.Fatal("draft changed results before Apply")
		}
		input(tcell.NewEventKey(tcell.KeyF3, 0, tcell.ModNone))
		if d.category != 2 {
			t.Fatal("section jump shortcut failed")
		}
		// All groups stay in the same scrollable table when navigating.
		if d.table.GetRowCount() != len(d.rows) {
			t.Fatal("section jump replaced the checkbox list")
		}
		input(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
		if v.app.GetFocus() != d.include {
			t.Fatal("Tab did not focus Local / Path Include")
		}
		input(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
		if v.app.GetFocus() != d.exclude {
			t.Fatal("Tab did not focus Local / Path Exclude")
		}
		input(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
		if !d.actions.HasFocus() {
			t.Fatal("Tab did not focus action buttons")
		}
		input(tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone))
		if v.app.GetFocus() != d.exclude {
			t.Fatal("Shift-Tab did not return to Exclude")
		}
		input(tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone))
		input(tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone))
		if !d.table.HasFocus() {
			t.Fatal("Shift-Tab did not return to highlighted checkbox")
		}
		input(tcell.NewEventKey(tcell.KeyF5, 0, tcell.ModNone))
		if v.selectionPopup != nil || !v.selections.active() || len(v.visible) != 1 {
			t.Fatal("Apply did not commit and close")
		}
		if v.app.GetFocus() != v.detail {
			t.Fatal("popup did not restore focus")
		}
		v.openSelections()
		v.selectionPopup.setCategory(false)
		input(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
		if len(v.selections[0]) != 1 {
			t.Fatal("cancel changed applied selections")
		}
		v.openSelections()
		v.selectionPopup.actions.GetButton(2).InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(p tview.Primitive) { v.app.SetFocus(p) })
		input(tcell.NewEventKey(tcell.KeyF5, 0, tcell.ModNone))
		if v.selections.active() {
			t.Fatal("Reset all did not clear restrictions")
		}
		screen.Fini()
	}
}

func TestSelectionChoicesOnlyCurrentSnapshot(t *testing.T) {
	v := newView(false, "no matching text", false)
	v.snapshot.Sockets = []discovery.Socket{fixture()}
	v.selections = selections{{"vsock": "vsock"}, {"CONNECTED": "CONNECTED"}, {"uid:9999": "old user"}, {"DGRAM": "DGRAM"}}
	v.render("")
	if len(v.visible) != 0 {
		t.Fatal("test fixture must be hidden by filters")
	}
	choices := v.selectionChoices()
	for group, want := range []string{"unix", "LISTEN", "name:alice", "STREAM"} {
		if len(choices[group]) != 1 || choices[group][0].key != want {
			t.Fatalf("group %s offered unavailable values: %+v", selectionNames[group], choices[group])
		}
	}
	v.snapshot.Sockets = []discovery.Socket{{Protocol: "udp", State: "BOUND", Type: "DGRAM", Inode: 99}}
	choices = v.selectionChoices()
	for group, want := range []string{"udp", "BOUND", "unknown", "DGRAM"} {
		if len(choices[group]) != 1 || choices[group][0].key != want {
			t.Fatalf("group %s did not follow latest snapshot: %+v", selectionNames[group], choices[group])
		}
	}
}

func TestSelectionPopupEmptySnapshot(t *testing.T) {
	v := newView(false, "", false)
	v.render("")
	v.openSelections()
	d := v.selectionPopup
	for group := range d.choices {
		if len(d.choices[group]) != 0 {
			t.Fatal("empty snapshot offered checkbox options")
		}
		d.jump(group)
	}
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(100, 28)
	v.pages.SetRect(0, 0, 100, 28)
	v.pages.Draw(screen)
	if !d.actions.HasFocus() {
		t.Fatal("empty popup must focus its action buttons")
	}
	d.reset()
	d.apply()
	if v.selections.active() {
		t.Fatal("reset empty popup left restrictions")
	}
}

func TestSelectionCheckboxMouseAndNavigation(t *testing.T) {
	v := newView(false, "", false)
	v.snapshot.Sockets = []discovery.Socket{fixture()}
	v.render("")
	v.openSelections()
	d := v.selectionPopup
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(100, 28)
	v.pages.SetRect(0, 0, 100, 28)
	d.jump(3)
	v.pages.Draw(screen)
	row, _ := d.table.GetSelection()
	item := d.rows[row]
	before := d.draft[item.category][item.option.key]
	x, y, _, height := d.table.GetInnerRect()
	clicked := false
	for pos := y; pos < y+height; pos++ {
		r, c := d.table.CellAt(x, pos)
		if r == row && c == 0 {
			d.table.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x, pos, tcell.ButtonNone, tcell.ModNone), func(p tview.Primitive) { v.app.SetFocus(p) })
			clicked = true
			break
		}
	}
	if !clicked || d.draft[item.category][item.option.key] == before {
		t.Fatal("mouse click did not toggle the scrolled checkbox")
	}
	v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, ' ', tcell.ModNone))
	if d.draft[item.category][item.option.key] != before {
		t.Fatal("Space did not toggle checkbox")
	}
	d.jump(0)
	for i := 0; i < len(d.choices[0]); i++ {
		d.table.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), func(p tview.Primitive) { v.app.SetFocus(p) })
	}
	row, _ = d.table.GetSelection()
	if d.rows[row].heading || d.rows[row].category != 1 {
		t.Fatal("Down did not skip section heading and reach next group's checkbox")
	}
}

func TestSelectionPopupApplyAndCancelKeys(t *testing.T) {
	for _, key := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone),
		tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone),
	} {
		v := newView(false, "", false)
		v.snapshot.Sockets = []discovery.Socket{fixture()}
		v.render("")
		v.app.SetFocus(v.detail)
		v.openSelections()
		v.selectionPopup.setCategory(false)
		v.app.GetInputCapture()(key)
		if v.selectionPopup != nil || v.pages.HasPage("selections") || v.selections.active() {
			t.Fatal("cancel key failed to discard draft and close popup")
		}
		if v.app.GetFocus() != v.detail {
			t.Fatal("cancel key did not restore previous focus")
		}
	}
	for _, buttonsFocused := range []bool{false, true} {
		v := newView(false, "", false)
		v.snapshot.Sockets = []discovery.Socket{fixture()}
		v.render("")
		v.openSelections()
		d := v.selectionPopup
		d.setCategory(false)
		if buttonsFocused {
			d.actions.SetFocus(0)
			v.app.SetFocus(d.actions)
		}
		v.app.GetInputCapture()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		if v.selectionPopup != nil || !v.selections.active() || len(v.visible) != 0 {
			t.Fatal("Enter did not apply exact draft and close popup")
		}
	}
}
