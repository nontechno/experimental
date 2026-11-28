package ui

import (
	"fmt"
	"io"
	"strings"

	"github.com/rivo/tview"
)

// Pad after styling and number grouping, using terminal cell widths. Tags do
// not consume columns, and wide Unicode characters can consume more than one.
func alignedDetailLine(cells []string, widths []int, right []bool) string {
	var b strings.Builder
	for i, cell := range cells {
		padding := max(0, widths[i]-tview.TaggedStringWidth(cell))
		alignRight := i < len(right) && right[i]
		if alignRight {
			b.WriteString(strings.Repeat(" ", padding))
		}
		b.WriteString(cell)
		if !alignRight && i < len(cells)-1 {
			b.WriteString(strings.Repeat(" ", padding))
		}
		if i < len(cells)-1 {
			b.WriteString("  ")
		}
	}
	return b.String()
}

type detailRow struct {
	cells     []string
	right     []bool
	spanValue bool
}

func writeMetadataTable(b io.Writer, colors palette, headers []string, rows []detailRow) {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = tview.TaggedStringWidth(h)
	}
	for _, row := range rows {
		for i, cell := range row.cells {
			if row.spanValue && i > 0 {
				continue
			}
			widths[i] = max(widths[i], tview.TaggedStringWidth(cell))
		}
	}
	fmt.Fprintln(b, colors.heading(alignedDetailLine(headers, widths, nil)))
	for _, row := range rows {
		if row.spanValue {
			label := row.cells[0] + strings.Repeat(" ", max(0, widths[0]-tview.TaggedStringWidth(row.cells[0])))
			fmt.Fprintln(b, " "+label+"  "+row.cells[1])
			continue
		}
		fmt.Fprintln(b, " "+alignedDetailLine(row.cells, widths, row.right))
	}
}

func writeIOCounters(b io.Writer, text string, colors palette) {
	var rows []detailRow
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			rows = append(rows, detailRow{cells: []string{colors.styled(plainTableCell(line), "value"), ""}})
			continue
		}
		rows = append(rows, detailRow{cells: []string{colors.styled(plainTableCell(key), "label"), colors.styled(strings.TrimSpace(value), "decimal")}, right: []bool{false, true}})
	}
	writeMetadataTable(b, colors, []string{"Counter", "Value"}, rows)
}

func writeControlGroups(b io.Writer, text string, colors palette) {
	var rows []detailRow
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		columns := strings.SplitN(line, ":", 3)
		for len(columns) < 3 {
			columns = append(columns, "")
		}
		rows = append(rows, detailRow{cells: []string{colors.styled(columns[0], "decimal"), colors.styled(plainTableCell(columns[1]), "value"), colors.styled(plainTableCell(columns[2]), "value")}, right: []bool{true, false, false}})
	}
	writeMetadataTable(b, colors, []string{"Hierarchy", "Controllers", "Path"}, rows)
}
