package ui

import (
	"strings"

	"sockets/internal/discovery"
	"sockets/internal/report"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type resourceTableState struct {
	column     int
	descending bool
	lastUsed   uint64
}
type resourceTableLayout struct {
	id                  string
	header, last, width int
	starts              []int
	state               *resourceTableState
}

// Logical line positions remain exact because the detail view does not wrap.
// Each resource table keeps its sort; horizontal scrolling belongs to the
// complete details window, including metadata and both resource tables.
type detailDocument struct {
	view      *tview.TextView
	colors    palette
	focus     func()
	socket    discovery.Socket
	hasSocket bool
	states    map[string]*resourceTableState
	tables    []resourceTableLayout
	context   report.Context
	clock     uint64
	headings  map[int]bool
}

type detailBuilder struct {
	strings.Builder
	lines    int
	document *detailDocument
	tables   []resourceTableLayout
}

func (b *detailBuilder) Write(p []byte) (int, error) {
	b.lines += strings.Count(string(p), "\n")
	return b.Builder.Write(p)
}
func (b *detailBuilder) WriteString(s string) (int, error) {
	b.lines += strings.Count(s, "\n")
	return b.Builder.WriteString(s)
}
func (b *detailBuilder) WriteByte(c byte) error {
	if c == '\n' {
		b.lines++
	}
	return b.Builder.WriteByte(c)
}

func newDetailDocument(view *tview.TextView, colors palette, focus func()) *detailDocument {
	d := &detailDocument{view: view, colors: colors, focus: focus, states: map[string]*resourceTableState{}}
	view.SetInputCapture(d.input)
	view.SetMouseCapture(d.mouse)
	return d
}

func (d *detailDocument) show(socket discovery.Socket) {
	d.socket = socket
	d.hasSocket = true
	d.render()
}

func (d *detailDocument) clear(text string) {
	d.hasSocket = false
	d.tables = nil
	d.headings = nil
	d.socket = discovery.Socket{}
	d.context = report.Context{}
	d.states = map[string]*resourceTableState{}
	d.view.SetText(text)
}

func (d *detailDocument) render() {
	if !d.hasSocket {
		return
	}
	text, tables := buildDetails(d.socket, d.colors, d)
	d.tables = tables
	d.headings = map[int]bool{}
	marker := strings.SplitN(d.colors.heading(""), "]", 2)[0] + "]"
	for line, content := range strings.Split(text, "\n") {
		if strings.Contains(content, marker) {
			d.headings[line] = true
		}
	}
	d.pruneStates()
	d.view.SetText(text)
}

func (d *detailDocument) redraw() {
	row, column := d.view.GetScrollOffset()
	d.render()
	d.view.ScrollTo(row, column)
}

func (d *detailDocument) tableAt(event *tcell.EventMouse) *resourceTableLayout {
	x, y := event.Position()
	left, top, width, height := d.view.GetInnerRect()
	if x < left || x >= left+width || y < top || y >= top+height {
		return nil
	}
	scrollRow, _ := d.view.GetScrollOffset()
	line := y - top + scrollRow
	for i := range d.tables {
		table := &d.tables[i]
		if line >= table.header && line <= table.last {
			return table
		}
	}
	return nil
}

func (d *detailDocument) mouse(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	if !d.view.InRect(event.Position()) {
		return action, event
	}
	table := d.tableAt(event)
	if action == tview.MouseLeftClick {
		if table == nil {
			return action, event
		}
		d.focus()
		left, top, _, _ := d.view.GetInnerRect()
		scrollRow, scrollColumn := d.view.GetScrollOffset()
		x, y := event.Position()
		if y-top+scrollRow == table.header {
			position := x - left + scrollColumn - 1
			for column, start := range table.starts {
				end := table.width
				if column+1 < len(table.starts) {
					end = table.starts[column+1]
				}
				if position >= start && position < end {
					if table.state.column == column {
						table.state.descending = !table.state.descending
					} else {
						table.state.column = column
						table.state.descending = false
					}
					break
				}
			}
		}
		d.redraw()
		return tview.MouseConsumed, nil
	}
	if action == tview.MouseScrollLeft || action == tview.MouseScrollRight {
		// Consume wheel events over metadata too, so a fullscreen detail
		// view cannot accidentally pan the hidden main socket table.
		d.focus()
		delta := 8
		if action == tview.MouseScrollLeft {
			delta = -delta
		}
		d.pan(delta)
		return tview.MouseConsumed, nil
	}
	return action, event
}

func (d *detailDocument) pan(delta int) {
	row, column := d.view.GetScrollOffset()
	d.view.ScrollTo(row, max(0, column+delta))
}

func (d *detailDocument) input(event *tcell.EventKey) *tcell.EventKey {
	if event.Key() == tcell.KeyLeft || event.Key() == tcell.KeyRight {
		delta := 8
		if event.Key() == tcell.KeyLeft {
			delta = -delta
		}
		d.pan(delta)
		return nil
	}
	return event
}

const maxDetailSortStates = 512

// Retain a small recent history, protecting all tables in the current view.
// This also bounds the history if processes continuously exit and restart.
func (d *detailDocument) pruneStates() {
	d.clock++
	active := make(map[string]bool, len(d.tables))
	for _, table := range d.tables {
		active[table.id] = true
		table.state.lastUsed = d.clock
	}
	limit := max(maxDetailSortStates, len(active))
	for len(d.states) > limit {
		oldest := ""
		var age uint64
		for id, state := range d.states {
			if !active[id] && (oldest == "" || state.lastUsed < age) {
				oldest, age = id, state.lastUsed
			}
		}
		if oldest == "" {
			return
		}
		delete(d.states, oldest)
	}
}
