package ui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestDetailSortHistoryIsBoundedAndClearReleasesData(t *testing.T) {
	v := newView(false, "", false)
	d := v.detailDocument
	s := fixture()
	for pid := 1000; pid < 1800; pid++ {
		s.Owners[0].Process.PID = pid
		d.show(s)
		if len(d.states) > maxDetailSortStates {
			t.Fatal("sort history grew beyond its bound")
		}
	}
	d.states["1799/files"].descending = true
	d.show(s)
	if !d.states["1799/files"].descending {
		t.Fatal("active table sort was evicted")
	}
	d.clear("empty")
	if len(d.states) != 0 || len(d.socket.Owners) != 0 || d.hasSocket || d.tables != nil {
		t.Fatal("clear retained process data or sort history")
	}
}

func TestScrolledAwaySectionTitleKeepsFullBackground(t *testing.T) {
	for _, light := range []bool{false, true} {
		v := newView(false, "", light)
		d := v.detailDocument
		d.show(resourceFixture())
		lines := strings.Split(v.detail.GetText(true), "\n")
		header := -1
		for i, line := range lines {
			if strings.Contains(line, "Parent process (PPID app)") {
				header = i
				break
			}
		}
		if header < 0 {
			t.Fatal("missing heading")
		}
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		screen.SetSize(80, 12)
		v.detail.SetRect(0, 0, 80, 12)
		v.detail.ScrollTo(header, 150)
		v.detail.Draw(screen)
		v.paintSectionBackgrounds(screen)
		x, y, width, _ := v.detail.GetInnerRect()
		row, col := v.detail.GetScrollOffset()
		if col < 100 {
			t.Fatal("test did not scroll past the heading text")
		}
		for i := x; i < x+width; i++ {
			_, _, style, _ := screen.GetContent(i, y+header-row)
			_, bg, _ := style.Decompose()
			if bg != v.colors.headingBackground {
				t.Fatal("scrolled heading background disappeared")
			}
		}
		screen.Fini()
	}
}
