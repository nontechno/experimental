package ui

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type selectionRow struct {
	category int
	option   choice
	heading  bool
}

type selectionDialog struct {
	v                *view
	choices          [4][]choice
	draft            [4]map[string]bool
	dirty            [4]bool
	allowAll         [4]bool
	category         int
	table            *tview.Table
	rows             []selectionRow
	firstRows        [4]int
	actions          *tview.Form
	include, exclude *tview.InputField
	previous         tview.Primitive
}

func (v *view) openSelections() {
	if v.selectionPopup != nil {
		return
	}
	d := &selectionDialog{v: v, choices: v.selectionChoices(), previous: v.app.GetFocus()}
	for i := range d.draft {
		d.draft[i] = map[string]bool{}
		for _, option := range d.choices[i] {
			_, selected := v.selections[i][option.key]
			d.draft[i][option.key] = v.selections[i] == nil || selected
		}
	}
	v.selectionPopup = d
	d.table = tview.NewTable().SetSelectable(true, false)
	d.table.SetBackgroundColor(v.colors.background).SetBorder(true).SetBorderColor(v.colors.border).SetTitleColor(v.colors.accent)
	selectionBackground := tcell.ColorDarkCyan
	if v.colors.light {
		selectionBackground = tcell.ColorNavy
	}
	d.table.SetSelectedStyle(tcell.StyleDefault.Background(selectionBackground).Foreground(tcell.ColorWhite).Bold(true))
	d.buildRows()
	d.table.SetSelectionChangedFunc(func(row, _ int) {
		if row >= 0 && row < len(d.rows) {
			d.category = d.rows[row].category
			d.table.SetTitle(" " + selectionNames[d.category] + " · Space toggles · Enter applies ")
		}
	})
	d.table.SetSelectedFunc(func(_, _ int) { d.apply() })
	d.actions = d.newActions().
		AddButton("All", func() { d.setCategory(true) }).
		AddButton("None", func() { d.setCategory(false) }).
		AddButton("Reset all", d.reset).
		AddButton("Apply", d.apply).AddButton("Cancel", d.close)
	d.include = d.newLocalInput(" Include ", v.local.include)
	d.exclude = d.newLocalInput(" Exclude ", v.local.exclude)
	localPanel := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(d.include, 1, 0, true).AddItem(d.exclude, 1, 0, false)
	localPanel.SetBackgroundColor(v.colors.background).SetBorder(true).SetBorderColor(v.colors.border).SetTitleColor(v.colors.accent).SetTitle(" Local / Path · case-insensitive substring matching ")
	help := tview.NewTextView().SetText("↑/↓ move · Space toggle · Tab next area · Enter apply · Esc cancel\nF1–F4 sections · F7 Local/Path · F6 buttons · q cancels outside text fields\nAll/None affect highlighted section · Reset all also clears Include/Exclude")
	help.SetBackgroundColor(v.colors.background)
	help.SetTextColor(v.colors.foreground)
	content := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(d.table, 0, 1, true).AddItem(localPanel, 4, 0, false).AddItem(d.actions, 3, 0, false).AddItem(help, 3, 0, false)
	content.SetBackgroundColor(v.colors.background).SetBorder(true).SetBorderColor(v.colors.border).SetTitleColor(v.colors.accent).SetTitle(" Limit results · Apply to save ")
	center := tview.NewFlex().AddItem(nil, 0, 1, false).AddItem(content, 0, 12, true).AddItem(nil, 0, 1, false)
	popup := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(nil, 0, 1, false).AddItem(center, 0, 12, true).AddItem(nil, 0, 1, false)
	center.SetBackgroundColor(v.colors.background)
	popup.SetBackgroundColor(v.colors.background)
	popup.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		x, y := event.Position()
		if !content.InRect(x, y) {
			return tview.MouseConsumed, nil
		}
		return action, event
	})
	v.pages.AddPage("selections", popup, true, true)
	d.jump(0)
}

func (d *selectionDialog) buildRows() {
	p := d.v.colors
	for category, name := range selectionNames {
		row := len(d.rows)
		d.rows = append(d.rows, selectionRow{category: category, heading: true})
		d.table.SetCell(row, 0, tview.NewTableCell(" "+name+" ").SetExpansion(1).SetSelectable(false).
			SetTextColor(p.accent).SetBackgroundColor(p.headingBackground).SetAttributes(tcell.AttrBold).
			SetClickedFunc(func() bool { d.jump(category); return true }))
		d.firstRows[category] = row + 1
		if len(d.choices[category]) == 0 {
			d.rows = append(d.rows, selectionRow{category: category, heading: true})
			d.table.SetCell(row+1, 0, tview.NewTableCell(" (none available)").SetExpansion(1).SetSelectable(false).SetTextColor(p.foreground))
		}
		for _, option := range d.choices[category] {
			row := len(d.rows)
			d.rows = append(d.rows, selectionRow{category: category, option: option})
			d.table.SetCell(row, 0, tview.NewTableCell("").SetExpansion(1).SetTextColor(p.foreground).
				SetClickedFunc(func() bool { d.table.Select(row, 0); d.v.app.SetFocus(d.table); d.toggle(row); return true }))
		}
	}
	d.updateCheckboxes()
}

func (d *selectionDialog) updateCheckboxes() {
	for row, item := range d.rows {
		if item.heading {
			continue
		}
		mark := "[ ]"
		if d.draft[item.category][item.option.key] {
			mark = "[x]"
		}
		d.table.GetCell(row, 0).SetText(" " + tview.Escape(mark) + " " + safe(item.option.label))
	}
}

func (d *selectionDialog) toggle(row int) {
	if row < 0 || row >= len(d.rows) || d.rows[row].heading {
		return
	}
	item := d.rows[row]
	d.dirty[item.category] = true
	d.allowAll[item.category] = false
	d.draft[item.category][item.option.key] = !d.draft[item.category][item.option.key]
	d.updateCheckboxes()
}

func (d *selectionDialog) jump(category int) {
	if len(d.choices[category]) == 0 {
		d.category = category
		d.table.SetTitle(" " + selectionNames[category] + " · no options available ")
		d.actions.SetFocus(2)
		d.v.app.SetFocus(d.actions)
		return
	}
	d.table.Select(d.firstRows[category], 0)
	d.v.app.SetFocus(d.table)
}

func (d *selectionDialog) newActions() *tview.Form {
	p := d.v.colors
	f := tview.NewForm().SetHorizontal(true).SetButtonBackgroundColor(p.headingBackground).SetButtonTextColor(p.foreground).
		SetButtonActivatedStyle(tcell.StyleDefault.Background(p.accent).Foreground(p.background).Bold(true))
	f.SetBackgroundColor(p.background)
	return f
}

func (d *selectionDialog) newLocalInput(label, text string) *tview.InputField {
	p := d.v.colors
	field := tview.NewInputField().SetLabel(label).SetLabelWidth(9).SetFieldWidth(0).SetText(text).
		SetLabelStyle(tcell.StyleDefault.Foreground(p.accent).Background(p.background)).
		SetFieldBackgroundColor(p.field).SetFieldTextColor(p.foreground)
	field.SetBackgroundColor(p.background)
	return field
}

func (d *selectionDialog) focusLocal() { d.v.app.SetFocus(d.include) }

func (d *selectionDialog) setCategory(checked bool) {
	d.dirty[d.category] = true
	d.allowAll[d.category] = checked
	for key := range d.draft[d.category] {
		d.draft[d.category][key] = checked
	}
	d.updateCheckboxes()
	d.jump(d.category)
}

func (d *selectionDialog) reset() {
	d.include.SetText("")
	d.exclude.SetText("")
	for i := range d.draft {
		d.dirty[i] = true
		d.allowAll[i] = true
		for key := range d.draft[i] {
			d.draft[i][key] = true
		}
	}
	d.updateCheckboxes()
	d.jump(d.category)
}

func (d *selectionDialog) apply() {
	// A hidden, temporarily unavailable selection remains in effect unless
	// its group is edited or explicitly reset. Merely applying another group
	// must not silently broaden or replace that restriction.
	selected := d.v.selections
	for i, options := range d.choices {
		if !d.dirty[i] {
			continue
		}
		set := map[string]string{}
		for _, option := range options {
			if d.draft[i][option.key] {
				set[option.key] = option.label
			}
		}
		if !d.allowAll[i] && (len(options) == 0 || len(set) != len(options)) {
			selected[i] = set
		} else {
			selected[i] = nil
		}
	}
	d.v.selections = selected
	d.v.local = localFilter{include: d.include.GetText(), exclude: d.exclude.GetText()}
	d.v.render(d.v.selectedKey())
	d.close()
}

func (d *selectionDialog) close() {
	d.v.selectionPopup = nil
	d.v.pages.RemovePage("selections")
	d.v.app.SetFocus(d.previous)
}

func (d *selectionDialog) input(e *tcell.EventKey) *tcell.EventKey {
	focus := d.v.app.GetFocus()
	editingLocal := focus == d.include || focus == d.exclude
	switch {
	case e.Key() == tcell.KeyEscape || (e.Key() == tcell.KeyRune && e.Rune() == 'q' && !editingLocal):
		d.close()
		return nil
	case e.Key() >= tcell.KeyF1 && e.Key() <= tcell.KeyF4:
		d.jump(int(e.Key() - tcell.KeyF1))
		return nil
	case e.Key() == tcell.KeyEnter || e.Key() == tcell.KeyF5:
		d.apply()
		return nil
	case e.Key() == tcell.KeyF6:
		d.v.app.SetFocus(d.actions)
		return nil
	case e.Key() == tcell.KeyF7:
		d.focusLocal()
		return nil
	case e.Key() == tcell.KeyRune && e.Rune() == ' ' && d.table.HasFocus():
		row, _ := d.table.GetSelection()
		d.toggle(row)
		return nil
	case e.Key() == tcell.KeyTab || e.Key() == tcell.KeyBacktab:
		back := e.Key() == tcell.KeyBacktab
		if focus == d.include {
			if back {
				d.v.app.SetFocus(d.table)
			} else {
				d.v.app.SetFocus(d.exclude)
			}
			return nil
		}
		if focus == d.exclude {
			if back {
				d.focusLocal()
			} else {
				d.actions.SetFocus(0)
				d.v.app.SetFocus(d.actions)
			}
			return nil
		}
		if d.table.HasFocus() {
			if back {
				d.actions.SetFocus(d.actions.GetButtonCount() - 1)
				d.v.app.SetFocus(d.actions)
			} else {
				d.focusLocal()
			}
			return nil
		}
		_, button := d.actions.GetFocusedItemIndex()
		if back && button == 0 {
			d.v.app.SetFocus(d.exclude)
			return nil
		}
		if !back && button == d.actions.GetButtonCount()-1 {
			d.v.app.SetFocus(d.table)
			return nil
		}
	}
	return e
}
