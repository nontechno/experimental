package ui

import (
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"sockets/internal/discovery"

	"github.com/rivo/tview"
)

var appSocketHeaders = []string{"FD(S)", "PROTO", "TYPE", "STATE", "NAMESPACE", "LOCAL / PATH", "REMOTE", "RX", "TX", "INODE"}
var appFileHeaders = []string{"FD/SOURCE", "NAME", "ACCESS", "TYPE", "FLAGS (OCT)", "OFFSET", "SIZE", "MODE / MAP PERMS", "INODE", "MOUNT", "PATH", "NOTES"}

func writeProcessResources(b *detailBuilder, p *discovery.Process, colors palette) {
	socketID := strconv.Itoa(p.PID) + "/sockets"
	fileID := strconv.Itoa(p.PID) + "/files"
	colors.fprintf(b, "\n%s\n", colors.heading(fmt.Sprintf("All application sockets · unfiltered, all states (%s)", groupDecimal(strconv.Itoa(len(p.Sockets))))))
	var sockets [][]string
	for _, held := range p.Sockets {
		s := held.Socket
		var fds []string
		for _, fd := range held.FDs {
			fds = append(fds, strconv.Itoa(fd))
		}
		rx, tx := queueColumns(s)
		sockets = append(sockets, []string{strings.Join(fds, ","), s.Protocol, s.Type, s.State, unknownValue(s.Namespace), s.Local, unknownValue(s.Remote), rx, tx, strconv.FormatUint(s.Inode, 10)})
	}
	writeDetailTable(b, colors, socketID, appSocketHeaders, sockets, map[int]int{0: 10, 7: 10, 8: 10, 9: 10})
	if p.Sockets == nil {
		colors.detailf(b, "%s\n", warningText("Socket inventory is unavailable in this snapshot."))
	}
	colors.fprintf(b, "\n%s\n", colors.heading(fmt.Sprintf("Application files and other descriptors (%s)", groupDecimal(strconv.Itoa(len(p.Files))))))
	var files [][]string
	for _, file := range p.Files {
		source := file.Source
		if file.FD != nil {
			source = strconv.Itoa(*file.FD)
		}
		var notes []string
		if file.Deleted {
			notes = append(notes, "deleted")
		}
		if file.Regions > 0 {
			notes = append(notes, fmt.Sprintf("%d mapped region(s)", file.Regions))
		}
		notes = append(notes, file.Errors...)
		inode := "—"
		if file.Inode != 0 {
			inode = strconv.FormatUint(file.Inode, 10)
		}
		files = append(files, []string{source, file.Name, unknownValue(file.Access), file.Kind, unknownValue(file.Flags), optionalNumber(file.Position), optionalNumber(file.Size), unknownValue(file.Mode), inode, unknownValue(file.MountID), file.Path, strings.Join(notes, "; ")})
	}
	writeDetailTable(b, colors, fileID, appFileHeaders, files, map[int]int{0: 10, 4: 8, 5: 10, 6: 10, 8: 10, 9: 10})
	if p.Files == nil {
		colors.detailf(b, "%s\n", warningText("File inventory is unavailable in this snapshot."))
	}
	colors.hint(b, "FD rows show open access modes; mmap rows show memory permissions (p = private, s = shared).\nClick a table header to sort; click again to reverse (▲ / ▼).\nLeft/Right and horizontal mouse wheels scroll the entire details window.\nSockets are listed above; cwd, root and exe rows are process references.\n")
}

func optionalNumber(n *int64) string {
	if n == nil {
		return "—"
	}
	return strconv.FormatInt(*n, 10)
}
func unknownValue(value string) string {
	if value == "" {
		return "—"
	}
	return value
}

// Use display-cell widths, rather than byte counts, for Unicode names. Rows
// stay on one logical line and preserve full paths for horizontal scrolling.
func writeDetailTable(b *detailBuilder, colors palette, id string, headers []string, rows [][]string, numeric map[int]int) {
	headers = append([]string(nil), headers...)
	var state *resourceTableState
	if b.document != nil {
		state = b.document.states[id]
		if state == nil {
			state = &resourceTableState{}
			b.document.states[id] = state
		}
		rows = sortedResourceRows(rows, state, numeric)
		arrow := "▲"
		if state.descending {
			arrow = "▼"
		}
		headers[state.column] += " " + arrow
	}
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = tview.TaggedStringWidth(h)
	}
	escaped := make([][]string, len(rows))
	for i, row := range rows {
		escaped[i] = make([]string, len(headers))
		for column, value := range row {
			role := "value"
			if base, ok := numeric[column]; ok {
				if base == 8 {
					role = "octal"
				} else {
					role = "decimal"
				}
			}
			if strings.HasSuffix(id, "/files") && column == 11 && (strings.Contains(value, "deleted") || !strings.HasSuffix(value, "mapped region(s)") && value != "") {
				role = "warning"
			} else if strings.HasSuffix(id, "/files") && column == 11 && strings.HasSuffix(value, "mapped region(s)") {
				role = "decimal"
			}
			if strings.HasSuffix(id, "/sockets") && column == 0 {
				value = strings.ReplaceAll(value, ",", "; ")
			}
			escaped[i][column] = colors.styled(plainTableCell(value), role)
			widths[column] = max(widths[column], tview.TaggedStringWidth(escaped[i][column]))
		}
	}
	right := make([]bool, len(headers))
	for column := range numeric {
		right[column] = true
	}
	starts := make([]int, len(headers))
	width := 0
	for column, w := range widths {
		starts[column] = width
		width += w
		if column < len(widths)-1 {
			width += 2
		}
	}
	headerLine := b.lines
	b.WriteString(colors.heading(alignedDetailLine(headers, widths, nil)))
	b.WriteByte('\n')
	for _, row := range escaped {
		b.WriteByte(' ')
		b.WriteString(alignedDetailLine(row, widths, right))
		b.WriteByte('\n')
	}
	if len(rows) == 0 {
		colors.hint(b, " (none available)\n")
	}
	if state != nil {
		b.tables = append(b.tables, resourceTableLayout{id: id, header: headerLine, last: b.lines - 1, width: width, starts: starts, state: state})
	}
}

func plainTableCell(value string) string {
	var b strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sortedResourceRows(rows [][]string, state *resourceTableState, numeric map[int]int) [][]string {
	type item struct {
		cells  []string
		number *big.Int
	}
	items := make([]item, len(rows))
	base, isNumber := numeric[state.column]
	for i, row := range rows {
		items[i].cells = row
		if isNumber {
			value, _, _ := strings.Cut(row[state.column], ",")
			if number, ok := new(big.Int).SetString(value, base); ok {
				items[i].number = number
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		comparison := 0
		if isNumber && (a.number != nil || b.number != nil) {
			switch {
			case a.number == nil:
				comparison = 1
			case b.number == nil:
				comparison = -1
			default:
				comparison = a.number.Cmp(b.number)
			}
		} else {
			comparison = strings.Compare(a.cells[state.column], b.cells[state.column])
		}
		if state.descending {
			return comparison > 0
		}
		return comparison < 0
	})
	result := make([][]string, len(items))
	for i, item := range items {
		result[i] = item.cells
	}
	return result
}
