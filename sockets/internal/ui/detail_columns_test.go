package ui

import (
	"strings"
	"testing"

	"github.com/rivo/tview"
)

func TestIOCounterColumnsRightAlignGroupedValues(t *testing.T) {
	for _, light := range []bool{false, true} {
		var b strings.Builder
		writeMetadataText(&b, "I/O counters", "rchar: 7\nwchar: 1234567\ncancelled_write_bytes: -2048\nread_bytes: 18446744073709551615\n", theme(light))
		text := tview.NewTextView().SetDynamicColors(true).SetText(b.String()).GetText(true)
		lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
		right := len(lines[1])
		for i, value := range []string{"7", "1,234,567", "-2,048", "18,446,744,073,709,551,615"} {
			line := lines[i+1]
			if len(line) != right || !strings.HasSuffix(line, value) {
				t.Fatalf("counter not right-aligned: %q", line)
			}
		}
		if !strings.Contains(lines[0], "Counter") || !strings.Contains(lines[0], "Value") {
			t.Fatal("counter headers missing")
		}
	}
}

func TestResourceNumericColumnsRightAlign(t *testing.T) {
	v := newView(false, "", false)
	s := resourceFixture()
	d := v.detailDocument
	d.show(s)
	table := tableLayout(t, d, "123/files")
	rows := resourceDataLines(t, d, "123/files")
	for _, tc := range []struct {
		column int
		values []string
	}{{0, []string{"2", "10"}}, {4, []string{"02", "010"}}, {6, []string{"2", "10"}}, {8, []string{"2", "10"}}} {
		start := 1 + table.starts[tc.column]
		end := 1 + table.starts[tc.column+1] - 2
		for i, line := range rows {
			cell := string([]rune(line)[start:end])
			if strings.TrimSpace(cell) != tc.values[i] || !strings.HasSuffix(cell, tc.values[i]) {
				t.Fatalf("column %d not right-aligned: %q (start=%d end=%d row=%q)", tc.column, cell, start, end, line)
			}
		}
	}
}

func TestLongStatusListDoesNotPadEveryScalarRow(t *testing.T) {
	var b strings.Builder
	writeMap(&b, "Status", map[string]string{"Groups": strings.Repeat("10000 ", 1000), "Pid": "42", "Threads": "2", "VmRSS": "1234 kB"}, theme(false))
	text := tview.NewTextView().SetDynamicColors(true).SetText(b.String()).GetText(true)
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "Pid:") && strings.LastIndex(line, "42") > 80 {
			t.Fatal("long list pushed scalar outside a normal viewport")
		}
	}
	if len(text) > 10000 || strings.Count(text, "10,000") != 1000 {
		t.Fatal("long list was expanded with excessive padding or truncated")
	}
}
