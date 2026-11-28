package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"sockets/internal/report"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type reportDialog struct {
	v        *view
	document *detailDocument
	path     *tview.InputField
	message  *tview.TextView
	previous tview.Primitive
	payload  report.Report
	saving   bool
	cancel   context.CancelFunc
	results  chan reportResult
}

type reportResult struct {
	path string
	err  error
}

// The shield keeps clicks in empty dialog space from reaching the main view.
type reportModal struct{ *tview.Flex }

func (m *reportModal) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	handler := m.Flex.MouseHandler()
	return func(action tview.MouseAction, event *tcell.EventMouse, focus func(tview.Primitive)) (bool, tview.Primitive) {
		_, capture := handler(action, event, focus)
		return true, capture
	}
}

func (v *view) openReport(document *detailDocument) {
	if v.reportPopup != nil || document == nil || !document.hasSocket {
		return
	}
	d := &reportDialog{v: v, document: document, previous: v.app.GetFocus(), results: make(chan reportResult, 1)}
	d.payload = reportForDocument(document)
	v.reportPopup = d
	name := "app"
	pid := 0
	if len(document.socket.Owners) > 0 {
		name = document.socket.Owners[0].Process.Name
		pid = document.socket.Owners[0].Process.PID
	}
	name = safeReportName(name)
	if len(document.socket.Owners) > 1 {
		name = "apps-" + name
	}
	filename := fmt.Sprintf("sockets-%s-pid%d-%s.md", name, pid, time.Now().Format("20060102T150405.000000000"))
	// Resolve relative paths in the I/O worker; Getwd can itself block.
	path := filename
	p := v.colors
	form := tview.NewForm().AddInputField("Report path", path, 0, nil, nil).AddButton("Save", d.save).AddButton("Cancel", d.close).
		SetLabelColor(p.accent).SetFieldBackgroundColor(p.field).SetFieldTextColor(p.foreground).
		SetButtonBackgroundColor(p.headingBackground).SetButtonTextColor(p.foreground).
		SetButtonActivatedStyle(tcell.StyleDefault.Background(p.accent).Foreground(p.background))
	form.SetBackgroundColor(p.background)
	d.path = form.GetFormItem(0).(*tview.InputField)
	d.path.SetLabelStyle(tcell.StyleDefault.Foreground(p.accent).Background(p.background))
	d.message = tview.NewTextView().SetText("Enter saves · Esc cancels · Existing files are not overwritten\nReports include all collected app fields, sockets and files.")
	d.message.SetBackgroundColor(p.background)
	d.message.SetTextColor(p.foreground)
	content := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(form, 7, 0, true).AddItem(d.message, 3, 0, false)
	content.SetBorder(true).SetTitle(" Save application report · Markdown ").SetTitleColor(p.accent).SetBorderColor(p.border).SetBackgroundColor(p.background)
	center := tview.NewFlex().AddItem(nil, 0, 1, false).AddItem(content, 0, 12, true).AddItem(nil, 0, 1, false)
	frame := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(nil, 0, 1, false).AddItem(center, 12, 0, true).AddItem(nil, 0, 1, false)
	frame.SetBackgroundColor(p.background)
	center.SetBackgroundColor(p.background)
	v.pages.AddPage("report", &reportModal{frame}, true, true)
	v.app.SetFocus(form)
}

func (d *reportDialog) input(event *tcell.EventKey) *tcell.EventKey {
	if event.Key() == tcell.KeyEscape {
		d.close()
		return nil
	}
	if event.Key() == tcell.KeyEnter {
		d.save()
		return nil
	}
	return event
}

func (d *reportDialog) save() {
	if d.saving {
		return
	}
	d.saving = true
	d.payload.GeneratedAt = time.Now()
	ctx, cancel := context.WithCancel(d.v.ctx)
	d.cancel = cancel
	path, payload := d.path.GetText(), d.payload
	d.message.SetText("Saving report… Esc cancels.")
	go func() {
		defer cancel()
		saved, err := report.SaveContext(ctx, path, payload)
		if ctx.Err() != nil {
			return
		}
		// Each dialog has one in-flight save and a reserved result slot.
		// Completion never competes with refreshes for the update queue.
		select {
		case d.results <- reportResult{saved, err}:
		case <-ctx.Done():
			return
		}
		// Keep retrying bounded wake attempts until accepted or the dialog
		// closes. A temporarily full screen queue must not strand the result.
		for !d.v.wake(ctx) {
			if ctx.Err() != nil {
				return
			}
		}
	}()
}

func (d *reportDialog) finish(result reportResult) {
	if d.v.reportPopup != d {
		return
	}
	d.saving = false
	if result.err != nil {
		d.message.SetText("Could not save report: " + plainTableCell(result.err.Error()) + "\nChoose another path or correct the error; Esc cancels.")
		return
	}
	d.v.savedReport = result.path
	d.close()
	d.document.view.SetTitle(" Application details · saved " + safe(filepath.Base(result.path)) + " · s report ")
	d.v.render(d.v.selectedKey())
}

func reportForDocument(document *detailDocument) report.Report {
	sorts := map[string]string{}
	for _, table := range document.tables {
		id, state := table.id, table.state
		direction := "ascending"
		if state.descending {
			direction = "descending"
		}
		headers := appSocketHeaders
		if strings.HasSuffix(id, "/files") {
			headers = appFileHeaders
		}
		name := fmt.Sprintf("column %d", state.column+1)
		if state.column >= 0 && state.column < len(headers) {
			name = headers[state.column]
		}
		sorts[id] = name + ", " + direction
	}
	return report.Report{Context: document.context, Socket: document.socket, TableSorts: sorts}
}

func (d *reportDialog) close() {
	if d.cancel != nil {
		d.cancel()
	}
	d.v.reportPopup = nil
	d.v.pages.RemovePage("report")
	d.v.app.SetFocus(d.previous)
}

func safeReportName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if b.Len() >= 48 {
			break
		}
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "app"
	}
	return b.String()
}

func (v *view) reportContext() report.Context {
	var filters []string
	if v.all {
		filters = append(filters, "main discovery mode: all states")
	} else {
		filters = append(filters, "main discovery mode: listening + bound datagrams")
	}
	if value := v.selections.description(); value != "" {
		filters = append(filters, value)
	}
	if value := v.local.description(); value != "" {
		filters = append(filters, value)
	}
	if v.query != "" {
		filters = append(filters, "text="+v.query)
	}
	return report.Context{CapturedAt: v.snapshot.Time, ScanDuration: v.snapshot.Duration, CurrentNamespace: v.snapshot.Namespace, Namespaces: v.snapshot.Namespaces, Warnings: v.snapshot.Warnings, Filters: strings.Join(filters, "; ")}
}
