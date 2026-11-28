package ui

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"sockets/internal/discovery"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type request struct{ all, paused bool }
type view struct {
	app                     *tview.Application
	pages                   *tview.Pages
	table                   *tview.Table
	detail, summary, footer *tview.TextView
	filter                  *tview.InputField
	snapshot                discovery.Snapshot
	visible                 []discovery.Socket
	query                   string
	sortBy                  int
	reverse, all, paused    bool
	requests                chan request
	colors                  palette
	rebuilding              bool
	selections              selections
	selectionPopup          *selectionDialog
	local                   localFilter
	columns                 []int
	detailDocument          *detailDocument
	overlayDocument         *detailDocument
	reportPopup             *reportDialog
	savedReport             string
	ctx                     context.Context
	updates                 chan func()
	screen                  tcell.Screen
}

func Run(ctx context.Context, interval time.Duration, all bool, filter string, light bool) error {
	initial, err := discovery.Scan(ctx, "/proc", all)
	if err != nil {
		return err
	}
	v := newView(all, filter, light)
	v.snapshot = initial
	v.render("")
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	v.ctx = ctx
	terminal, err := newTerminalScreen(ctx)
	if err != nil {
		return err
	}
	v.app.SetScreen(terminal)
	if terminal.initError != nil {
		return terminal.initError
	}
	terminal.EnableMouse()
	var once sync.Once
	v.app.SetBeforeDrawFunc(func(screen tcell.Screen) bool {
		once.Do(func() {
			v.screen = screen
			initialOpts, initialSnapshot := request{all: v.all, paused: v.paused}, v.snapshot
			go v.worker(ctx, interval, initialOpts, initialSnapshot)
			go func() { <-ctx.Done(); v.app.Stop() }()
		})
		return false
	})
	return v.app.Run()
}

func newView(all bool, filter string, light bool) *view {
	v := &view{app: tview.NewApplication(), all: all, query: filter, requests: make(chan request, 1), colors: theme(light), ctx: context.Background(), updates: make(chan func(), 16)}
	v.summary = tview.NewTextView().SetDynamicColors(true)
	v.footer = tview.NewTextView().SetDynamicColors(true)
	v.detail = tview.NewTextView().SetDynamicColors(true).SetScrollable(true).SetWrap(false)
	v.detail.SetBorder(true).SetTitle(" Selected app · Enter full details · s report · Tab to focus ")
	v.detailDocument = newDetailDocument(v.detail, v.colors, func() { v.app.SetFocus(v.detail) })
	v.table = tview.NewTable().SetFixed(1, 0).SetSelectable(true, false).SetSeparator(' ')
	v.table.SetBorder(true).SetTitle(" Sockets ")
	v.table.SetMouseCapture(v.headerSelectionMouse)
	v.table.SetSelectedStyle(tcell.StyleDefault.Background(tcell.ColorDarkCyan).Foreground(tcell.ColorWhite))
	v.table.SetSelectionChangedFunc(func(row, col int) {
		if !v.rebuilding {
			v.showDetail(row)
		}
	})
	v.filter = tview.NewInputField().SetLabel(" Filter / ").SetFieldWidth(0).SetText(filter)
	v.filter.SetChangedFunc(func(text string) { v.query = text; v.render(v.selectedKey()) })
	v.filter.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEscape {
			v.filter.SetText("")
		}
		v.app.SetFocus(v.table)
	})
	v.applyTheme()
	body := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(v.summary, 3, 0, false).AddItem(v.filter, 1, 0, false).
		AddItem(v.table, 0, 3, true).AddItem(v.detail, 0, 2, false).AddItem(v.footer, 2, 0, false)
	v.pages = tview.NewPages().AddPage("main", body, true, true)
	v.app.SetRoot(v.pages, true).EnableMouse(true).SetFocus(v.table)
	v.app.SetAfterDrawFunc(v.paintSectionBackgrounds)
	v.app.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		v.drainUpdates()
		if e.Key() == updateKey {
			return nil
		}
		if e.Key() == tcell.KeyCtrlC {
			v.app.Stop()
			return nil
		}
		if v.reportPopup != nil {
			return v.reportPopup.input(e)
		}
		if v.selectionPopup != nil {
			return v.selectionPopup.input(e)
		}
		if v.pages.HasPage("overlay") {
			if e.Rune() == 's' && v.overlayDocument != nil {
				v.openReport(v.overlayDocument)
				return nil
			}
			if e.Key() == tcell.KeyEscape || e.Rune() == 'q' {
				v.pages.RemovePage("overlay")
				v.overlayDocument = nil
				v.app.SetFocus(v.table)
				return nil
			}
			return e
		}
		if v.app.GetFocus() == v.filter {
			return e
		}
		key := v.selectedKey()
		switch e.Key() {
		case tcell.KeyTab:
			if v.app.GetFocus() == v.table {
				v.app.SetFocus(v.detail)
			} else {
				v.app.SetFocus(v.table)
			}
			return nil
		case tcell.KeyEscape:
			v.app.SetFocus(v.table)
			return nil
		case tcell.KeyEnter:
			r, _ := v.table.GetSelection()
			if r > 0 && r <= len(v.visible) {
				text := v.overlay(" Socket and application details ", "").SetWrap(false)
				document := newDetailDocument(text, v.colors, func() { v.app.SetFocus(text) })
				// Start with the pane's sorting choices, but keep fullscreen
				// horizontal offsets independent of the smaller detail pane.
				for id, state := range v.detailDocument.states {
					document.states[id] = &resourceTableState{column: state.column, descending: state.descending}
				}
				document.show(v.visible[r-1])
				document.context = v.detailDocument.context
				v.overlayDocument = document
			}
			return nil
		}
		switch e.Rune() {
		case 'q':
			v.app.Stop()
			return nil
		case '/':
			v.app.SetFocus(v.filter)
			return nil
		case 'r':
			v.refresh()
			return nil
		case ' ':
			v.paused = !v.paused
			v.refresh()
			return nil
		case 'a':
			v.all = !v.all
			v.refresh()
			v.render(key)
			return nil
		case 'p', 'f':
			v.openSelections()
			return nil
		case 's':
			if v.app.GetFocus() == v.detail {
				v.openReport(v.detailDocument)
				return nil
			}
			v.nextSortColumn()
			v.render(key)
			return nil
		case 'S':
			v.reverse = !v.reverse
			v.render(key)
			return nil
		case 'w':
			text := "No discovery warnings."
			if len(v.snapshot.Warnings) > 0 {
				text = strings.Join(v.snapshot.Warnings, "\n\n")
			}
			v.overlay(" Discovery warnings ", safe(text))
			return nil
		case '?':
			v.overlay(" Help ", v.colors.format(help))
			return nil
		}
		return e
	})
	return v
}

func (v *view) refresh() {
	r := request{v.all, v.paused}
	select {
	case v.requests <- r:
	default:
		select {
		case <-v.requests:
		default:
		}
		v.requests <- r
	}
}

func (v *view) worker(ctx context.Context, interval time.Duration, opts request, previous discovery.Snapshot) {
	var ticks <-chan time.Time
	if interval > 0 {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case opts = <-v.requests:
		case <-ticks:
			if opts.paused {
				continue
			}
		}
		snapshot, err := discovery.Scan(ctx, "/proc", opts.all)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			discovery.ApplyCPUInterval(&snapshot, previous)
		}
		mode := opts.all
		if !v.post(ctx, func() {
			if err != nil {
				v.footer.SetText(v.colors.format("[red]Refresh failed: %s", safe(err.Error())))
				return
			}
			// A newer mode change may already be queued; never display its
			// predecessor as a snapshot of the new mode.
			if mode != v.all {
				return
			}
			key := v.selectedKey()
			v.snapshot = snapshot
			v.render(key)
		}) && ctx.Err() != nil {
			return
		}
		if err == nil {
			previous = snapshot
		}
	}
}

func (v *view) selectedKey() string {
	r, _ := v.table.GetSelection()
	if r > 0 && r <= len(v.visible) {
		return v.visible[r-1].Key()
	}
	return ""
}

func (v *view) render(key string) {
	v.updateColumns()
	detailRow, detailCol := v.detail.GetScrollOffset()
	v.rebuilding = true
	defer func() { v.rebuilding = false }()
	v.visible = nil
	for _, s := range v.snapshot.Sockets {
		if !v.selections.matches(s) {
			continue
		}
		if !v.local.matches(s.Local) {
			continue
		}
		if !matches(s, v.query) {
			continue
		}
		v.visible = append(v.visible, s)
	}
	sort.SliceStable(v.visible, func(i, j int) bool {
		a, b := v.visible[i], v.visible[j]
		cmp := compareSockets(a, b, v.sortBy)
		if cmp == 0 {
			cmp = strings.Compare(a.Key(), b.Key())
		}
		if v.reverse {
			return cmp > 0
		}
		return cmp < 0
	})
	v.table.Clear()
	for display, c := range v.columns {
		h := headers[c]
		if v.columnLimited(c) {
			h += "*"
		}
		if c == v.sortBy {
			h += " " + v.sortDirection()
		}
		v.table.SetCell(0, display, tview.NewTableCell(h).SetTextColor(v.colors.accent).SetBackgroundColor(v.colors.headingBackground).SetSelectable(false).SetAttributes(tcell.AttrBold).SetClickedFunc(func() bool { v.sortColumn(c); return true }))
	}
	selected := 1
	unknown := 0
	for i, s := range v.visible {
		pids, names, users := ownerColumns(s)
		if len(s.Owners) == 0 {
			unknown++
		}
		rx, tx := queueColumns(s)
		cols := []string{s.Protocol, s.Namespace, s.State, pids, names, s.Local, users, s.Type, s.Remote, rx, tx, strconv.FormatUint(s.Inode, 10)}
		for display, c := range v.columns {
			text := cols[c]
			cell := tview.NewTableCell(safe(text)).SetTextColor(v.colors.foreground).SetMaxWidth(45)
			if c == 5 {
				cell.SetExpansion(1).SetMaxWidth(45)
			}
			if c == 4 {
				cell.SetMaxWidth(24)
			}
			if c == 2 && s.State == "LISTEN" {
				cell.SetTextColor(v.colors.success)
			}
			v.table.SetCell(i+1, display, cell)
		}
		if s.Key() == key {
			selected = i + 1
		}
	}
	if len(v.visible) > 0 {
		v.table.Select(selected, 0)
	} else {
		v.table.Select(0, 0)
	}
	v.showDetail(selected)
	if v.app.GetFocus() == v.detail || (key != "" && v.selectedKey() == key) {
		v.detail.ScrollTo(detailRow, detailCol)
	}
	mode := "listening + bound datagrams"
	if v.all {
		mode = "all socket states"
	}
	refresh := "live"
	if v.paused {
		refresh = "paused"
	}
	selectionStatus := "All protocols, states, users and types · f to limit results"
	v.table.SetTitle(" Sockets ")
	if v.selections.active() || v.local.active() || v.query != "" {
		v.table.SetTitle(" Sockets · LIMITED to current selection · f to edit ")
		description := v.selections.description()
		if v.local.active() {
			if description != "" {
				description += " · "
			}
			description += v.local.description()
		}
		if v.query != "" {
			if description != "" {
				description += " · "
			}
			description += "text=" + v.query
		}
		selectionStatus = v.colors.format("[yellow::b]LIMITED to current selection[-::-] · %s", safe(description))
	}
	scannedNamespaces := 0
	for _, ns := range v.snapshot.Namespaces {
		if len(ns.Protocols) > 0 {
			scannedNamespaces++
		}
	}
	v.summary.SetText(v.colors.format("[aqua::b] SOCKETS[-::-]  %d shown / %d discovered · %s · %s\n namespaces %d/%d · current %s · sort %s %s · scanned %d processes · %s (%s)\n%s", len(v.visible), len(v.snapshot.Sockets), mode, refresh, scannedNamespaces, len(v.snapshot.Namespaces), safe(v.snapshot.Namespace), sortNames[v.sortBy], v.sortDirection(), v.snapshot.ProcessesScanned, v.snapshot.Time.Format("15:04:05"), v.snapshot.Duration.Round(time.Millisecond), selectionStatus))
	status := v.colors.format("[gray]%d without visible owners · %d warnings", unknown, len(v.snapshot.Warnings))
	if len(v.snapshot.Warnings) > 0 {
		status += " · " + safe(v.snapshot.Warnings[0])
	}
	if v.savedReport != "" {
		status += " · Last report: " + safe(v.savedReport)
	}
	v.footer.SetText(v.colors.format("[aqua]/[-] text  [aqua]f/p[-] selections  [aqua]s[-] sort/report  [aqua]S[-] reverse  [aqua]a[-] all  [aqua]r[-] refresh  [aqua]Space[-] pause  [aqua]Enter[-] details  [aqua]w[-] warnings  [aqua]?[-] help  [aqua]q[-] quit\n") + status)
}

func (v *view) showDetail(row int) {
	scrollRow, scrollCol := v.detail.GetScrollOffset()
	preserve := v.app.GetFocus() == v.detail
	defer func() {
		if preserve {
			v.detail.ScrollTo(scrollRow, scrollCol)
		}
	}()
	if row <= 0 || row > len(v.visible) {
		v.detailDocument.clear("No matching sockets. Press f to review selections, clear the text filter, or press a to include all states.")
		return
	}
	v.detailDocument.context = v.reportContext()
	v.detailDocument.show(v.visible[row-1])
	v.detail.ScrollToBeginning()
}

func (v *view) overlay(title, text string) *tview.TextView {
	v.overlayDocument = nil
	t := tview.NewTextView().SetDynamicColors(true).SetScrollable(true).SetText(text)
	t.SetBorder(true).SetTitle(title + " · Esc / q close ")
	t.SetBackgroundColor(v.colors.background).SetBorderColor(v.colors.border).SetTitleColor(v.colors.accent)
	t.SetTextColor(v.colors.foreground)
	v.pages.AddPage("overlay", t, true, true)
	v.app.SetFocus(t)
	return t
}

func matches(s discovery.Socket, q string) bool {
	if q == "" {
		return true
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s %s %s %s %d %s %s", s.Protocol, s.Type, s.State, s.Local, s.Remote, s.Inode, s.UID, s.Namespace)
	for _, o := range s.Owners {
		p := o.Process
		fmt.Fprintf(&b, " %d %s %s %s %s", p.PID, p.Name, p.User, p.Executable, strings.Join(p.Arguments, " "))
	}
	return strings.Contains(strings.ToLower(b.String()), strings.ToLower(q))
}

func firstPID(s discovery.Socket) int {
	if len(s.Owners) > 0 {
		return s.Owners[0].Process.PID
	}
	return 0
}

func queueColumns(s discovery.Socket) (string, string) {
	if !s.QueuesAvailable {
		return "—", "—"
	}
	return strconv.FormatUint(s.RXQueue, 10), strconv.FormatUint(s.TXQueue, 10)
}
func ownerNames(s discovery.Socket) string { _, n, _ := ownerColumns(s); return n }
func ownerColumns(s discovery.Socket) (string, string, string) {
	if len(s.Owners) == 0 {
		return "—", "(owner unavailable)", s.UID
	}
	var pids, names, users []string
	for _, o := range s.Owners {
		pids = append(pids, strconv.Itoa(o.Process.PID))
		names = append(names, o.Process.Name)
		users = append(users, o.Process.User)
	}
	return strings.Join(pids, ","), strings.Join(names, ","), strings.Join(users, ",")
}

// Process names, arguments and paths are untrusted terminal input. Escape both
// terminal control characters and tview's markup syntax before rendering.
func safe(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (unicode.IsControl(r) && r != '\n' && r != '\t') || r == '\u2028' || r == '\u2029' {
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		} else {
			b.WriteRune(r)
		}
	}
	return tview.Escape(b.String())
}

const help = `[aqua::b]Socket inspector[-::-]

↑ / ↓, PgUp / PgDn    Select socket or scroll details
← / → in details      Scroll the entire details window horizontally
Enter                 Open complete socket and process details
Tab                   Switch between table and detail panel
/                     Focus text filter; Enter returns to table
Esc (in filter)       Clear filter and return to table
f / p                 Open checkbox selections and Local / Path filters
s / S                 Cycle sort column / reverse order
s in app details      Save a complete Markdown application report
Click header          Sort ascending; click again for descending
Click header *        Edit selections or Local / Path filters for that column
a                     Toggle all socket states
r                     Refresh now
Space                 Pause / resume automatic refresh (manual refresh works)
w                     Show discovery warnings
q / Ctrl-C            Quit

The filter searches protocol, type, state, addresses, inode, UID, PID,
application name, username, executable and command line.

In selections: all four groups share one scrollable checkbox list.
↑/↓ and PgUp/PgDn move the highlighted row; Space toggles it.
Tab cycles through the list, Local / Path Include and Exclude, and buttons.
F1–F4 jump to checkbox sections; F7 focuses Include. Enter/F5 applies.
Esc always cancels; q cancels outside text fields and types normally inside.
All/None affects the current section; Reset all checks every option and
clears both Local / Path fields. Changes take effect only on Apply.
Local / Path uses case-insensitive literal substring matching: a nonempty
Include must match, and a nonempty Exclude must not match. Exclude wins.
Values within a checkbox category are ORed; categories, Local / Path and
the text search are ANDed. LIMITED and header * mark active restrictions.
Users match any visible owner (or socket UID when owner is unavailable).
Selecting a state does not enable discovery of extra states: use a first.

Default: TCP/vsock listeners, bound UDP sockets, Unix stream/seqpacket
listeners and named Unix datagrams. UDP has no LISTEN state; BOUND
means an unconnected datagram endpoint. Connected UDP remains visible.
Unix abstract addresses start with @. Unnamed sockets appear with a.

Scope: all network namespaces discoverable through visible processes,
threads, namespace FDs and namespace mounts. NAMESPACE identifies the
socket's namespace, which can differ from its owner's current namespace.
The header counts scanned/discovered namespaces; warnings explain gaps.
The table hides NAMESPACE when only one namespace is discovered; details
and JSON keep the namespace identifier.
Each application's details include unfiltered socket and file tables.
Runtime includes uptime/start time, CPU usage/time, RSS/virtual/swap/peak
memory, threads, scheduling, page faults and I/O bytes when accessible.
CPU recent usage needs two samples; 100% means one logical CPU.
Image findings distinguish embedded build/debug metadata from inferences.
Application versions are separate from Go/Rust compiler versions; missing
versions and stripped/unknown language evidence are shown honestly.
Press s while details have focus, or in the full view, to choose a Markdown
report path. Enter saves, Esc cancels. The complete snapshot is captured
when the save dialog opens; existing reports are never overwritten.
Click a resource table's column header to sort; click again to reverse.
Each table shows its own ▲/▼ indicator. Numeric columns sort numerically.
Use Left/Right or a horizontal mouse wheel to scroll the entire details
window, including metadata and both tables. Sort choices and the pane
scroll position survive automatic refresh.
All held socket FDs are listed, including connected/unnamed sockets hidden
from the main list. File rows include open non-socket FDs, mapped files,
and cwd/root/exe references. FD access comes from open flags; mmap access
describes memory permissions. Unavailable metadata is marked explicitly.
Root can reveal more namespaces and owners, subject to capabilities and
container and /proc restrictions. Current is the inspector's namespace.
Queues are the raw kernel queue values; their meaning varies by protocol.
Unix/vsock queue counters are unavailable and displayed as —.
Snapshots are best effort: sockets and processes can change during a scan.
Command lines can contain secrets. Environment variables are not collected.

Use sockets -json to print a machine-readable snapshot.`
