package ui

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func selectionCategory(column int) int {
	switch column {
	case 0:
		return 0 // PROTO
	case 2:
		return 1 // STATE
	case 6:
		return 2 // USER(S)
	case 7:
		return 3 // TYPE
	default:
		return -1
	}
}

func (v *view) columnLimited(column int) bool {
	if column == 5 {
		return v.local.active()
	}
	category := selectionCategory(column)
	return category >= 0 && v.selections[category] != nil
}

// Keep the label's normal sorting action; only the appended star opens the
// corresponding selection section. Cell coordinates respect horizontal scroll.
func (v *view) headerSelectionMouse(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
	if action != tview.MouseLeftClick {
		return action, event
	}
	x, y := event.Position()
	innerX, innerY, width, height := v.table.GetInnerRect()
	if height <= 0 || y != innerY || x < innerX || x >= innerX+width {
		return action, event
	}
	row, display := v.table.CellAt(x, y)
	if row != 0 || display < 0 || display >= len(v.columns) {
		return action, event
	}
	column := v.columns[display]
	if !v.columnLimited(column) {
		return action, event
	}
	cell := v.table.GetCell(0, display)
	cellX, _, cellWidth := cell.GetLastPosition()
	starOffset := tview.TaggedStringWidth(headers[column])
	// A truncated cell replaces its last character with an ellipsis.
	if x != cellX+starOffset || starOffset >= cellWidth || (starOffset == cellWidth-1 && tview.TaggedStringWidth(cell.Text) > cellWidth) {
		return action, event
	}
	v.openSelections()
	if column == 5 {
		v.selectionPopup.focusLocal()
	} else {
		v.selectionPopup.jump(selectionCategory(column))
	}
	return tview.MouseConsumed, nil
}
