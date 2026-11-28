package ui

import (
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/rivo/tview"

	"sockets/internal/discovery"
)

func Details(s discovery.Socket) string {
	return details(s, theme(false))
}

func details(s discovery.Socket, colors palette) string {
	text, _ := buildDetails(s, colors, nil)
	return text
}

func buildDetails(s discovery.Socket, colors palette, document *detailDocument) (string, []resourceTableLayout) {
	b := detailBuilder{document: document}
	colors.hint(&b, "Press s to save app details as a Markdown report (details must have focus).\n")
	colors.detailf(&b, "%s %s · %s · %s · %s · %s · %s · %s\n", hintText("Colors:"), labelText("labels"), "discovered values", numberText("decimal"), hexText("hex"), detailValue{"octal", "octal"}, guessText("inferences"), warningText("warnings / unavailable"))
	rx, tx := queueColumns(s)
	colors.detailf(&b, "[aqua::b]%s %s · %s[-::-]\nLocal: %s\nRemote: %s\nInode: %d   Socket UID: %s   RX queue: %s   TX queue: %s   Flags: %s\n", s.Protocol, s.Type, s.State, s.Local, s.Remote, s.Inode, numberText(s.UID), numberText(rx), numberText(tx), hexText(s.Flags))
	colors.detailf(&b, "Network namespace: %s\n", s.Namespace)
	if len(s.Owners) == 0 {
		colors.detailf(&b, "\n%s\n", warningText("No visible owner. The process may have exited, be outside the visible PID namespace, or be hidden by permissions. Kernel sockets may have no process owner."))
	}
	for _, o := range s.Owners {
		p := o.Process
		colors.detailf(&b, "\n[aqua::b]%s · PID %d · PPID %d · %s[-::-]\n", p.Name, p.PID, p.PPID, p.User)
		colors.detailf(&b, "Socket FDs: %v   Total open FDs: %d\nExecutable: %s\nWorking directory: %s\nRoot: %s\n", numberText(strings.Trim(fmt.Sprint(o.FDs), "[]")), p.FDCount, p.Executable, p.CWD, p.Root)
		var args []string
		for _, a := range p.Arguments {
			args = append(args, strconv.Quote(a))
		}
		colors.detailf(&b, "Arguments: %s\n", strings.Join(args, " "))
		writeParentInfo(&b, p, colors)
		writeRuntimeInfo(&b, p.Runtime, colors)
		writeImageInfo(&b, p.Image, colors)
		writeProcessResources(&b, p, colors)
		writeMap(&b, "Process status", p.Status, colors)
		writeMap(&b, "Namespaces", p.Namespaces, colors)
		for _, section := range []struct{ name, text string }{{"Control groups", p.Cgroup}, {"I/O counters", p.IO}, {"Resource limits", p.Limits}} {
			if section.text != "" {
				colors.fprintf(&b, "\n%s\n", colors.heading(section.name))
				writeMetadataText(&b, section.name, section.text, colors)
			}
		}
		if len(p.Errors) > 0 {
			colors.fprintf(&b, "\n%s\n", colors.heading("Unavailable process metadata"))
			colors.detailf(&b, "%s\n", warningText(strings.Join(p.Errors, "\n")))
		}
	}
	return b.String(), b.tables
}

func writeMap(b io.Writer, title string, m map[string]string, colors palette) {
	if len(m) == 0 {
		return
	}
	colors.fprintf(b, "\n%s\n", colors.heading(title))
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var rows []detailRow
	hasUnits := false
	for _, k := range keys {
		value, role := m[k], "value"
		if typed, ok := statusValue(k, value).(detailValue); ok {
			role = typed.role
		}
		units := ""
		if fields := strings.Fields(value); role == "decimal" && len(fields) == 2 && fields[1] == "kB" {
			value, units = fields[0], fields[1]
			hasUnits = true
		}
		cell := colors.styled(plainTableCell(value), role)
		rows = append(rows, detailRow{cells: []string{colors.styled(plainTableCell(k+":"), "label"), cell, colors.styled(units, "value")}, right: []bool{false, role == "decimal" || role == "hex" || role == "octal", false}, spanValue: units == "" && tview.TaggedStringWidth(cell) > 96})
	}
	headers := []string{"Field", "Value", "Unit"}
	if !hasUnits {
		headers = headers[:2]
		for i := range rows {
			rows[i].cells = rows[i].cells[:2]
		}
	}
	writeMetadataTable(b, colors, headers, rows)
}

func statusValue(key, value string) any {
	if strings.HasPrefix(key, "Cap") || strings.Contains(" SigPnd ShdPnd SigBlk SigIgn SigCgt Cpus_allowed Mems_allowed ", " "+key+" ") {
		return hexText(value)
	}
	if key == "Umask" {
		return detailValue{value, "octal"}
	}
	if key != "Name" && value != "" && (value[0] >= '0' && value[0] <= '9' || value[0] == '-') && !strings.ContainsAny(value, "[]:") {
		return numberText(value)
	}
	return value
}
func writeMetadataText(b io.Writer, name, text string, colors palette) {
	switch name {
	case "Resource limits":
		writeLimitsTable(b, text, colors)
	case "I/O counters":
		writeIOCounters(b, text, colors)
	case "Control groups":
		writeControlGroups(b, text, colors)
	default:
		colors.detailf(b, "%s\n", text)
	}
}

// Measure formatted cells before padding: comma grouping can widen a value
// beyond its original /proc column. Keep the source spacing as a minimum.
func writeLimitsTable(b io.Writer, text string, colors palette) {
	type limitRow struct {
		cells  []string
		header bool
	}
	var rows []limitRow
	var widths []int
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		line = strings.TrimRight(line, " \t")
		columns := limitColumns.Split(line, -1)
		separators := limitColumns.FindAllString(line, -1)
		header := len(columns) > 1 && strings.TrimSpace(columns[0]) == "Limit"
		row := limitRow{header: header}
		for i, column := range columns {
			for len(widths) <= i {
				widths = append(widths, 0)
			}
			role := "value"
			if i == 0 || header {
				role = "label"
			} else if column == "unlimited" {
				role = "warning"
			} else if allDecimal(column) {
				role = "decimal"
			}
			cell := colors.styled(column, role)
			if header {
				cell = column
			}
			row.cells = append(row.cells, cell)
			widths[i] = max(widths[i], tview.TaggedStringWidth(cell))
			if i < len(separators) {
				widths[i] = max(widths[i], tview.TaggedStringWidth(safe(column))+len(separators[i])-2)
			}
		}
		rows = append(rows, row)
	}
	for _, row := range rows {
		right := make([]bool, len(row.cells))
		if !row.header {
			for i := range right {
				right[i] = i == 1 || i == 2
			}
		}
		line := alignedDetailLine(row.cells, widths, right)
		if row.header {
			fmt.Fprintln(b, colors.heading(line))
		} else {
			fmt.Fprintln(b, " "+line)
		}
	}
}

var limitColumns = regexp.MustCompile(` {2,}`)

func allDecimal(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
