package ui

import (
	"strings"
	"testing"

	"github.com/rivo/tview"
)

func TestLimitsColumnsStayAlignedAfterGrouping(t *testing.T) {
	const input = `Limit                     Soft Limit           Hard Limit           Units
Max data size             unlimited            unlimited            bytes
Max stack size            8388608              unlimited            bytes
Max processes             62866                62866                processes
Max open files            4095                 4096                 files
Max address space         18446744073709551615  18446744073709551615  bytes
Max nice priority         0                    0
`
	for _, light := range []bool{false, true} {
		var b strings.Builder
		writeMetadataText(&b, "Resource limits", input, theme(light))
		text := tview.NewTextView().SetDynamicColors(true).SetText(b.String()).GetText(true)
		lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
		soft := strings.Index(lines[0], "Soft Limit")
		hard := strings.Index(lines[0], "Hard Limit")
		units := strings.Index(lines[0], "Units")
		values := [][3]string{{"unlimited", "unlimited", "bytes"}, {"8,388,608", "unlimited", "bytes"}, {"62,866", "62,866", "processes"}, {"4,095", "4,096", "files"}, {"18,446,744,073,709,551,615", "18,446,744,073,709,551,615", "bytes"}, {"0", "0", ""}}
		for i, row := range values {
			line := lines[i+1]
			for col, start := range []int{soft, hard, units} {
				if row[col] == "" {
					continue
				}
				if col < 2 {
					end := []int{hard - 2, units - 2}[col]
					if len(line) < end || strings.TrimSpace(line[start:end]) != row[col] || !strings.HasSuffix(line[start:end], row[col]) {
						t.Fatalf("light=%v: column %d is not right-aligned: %q", light, col, line)
					}
				} else if len(line) < start || !strings.HasPrefix(line[start:], row[col]) {
					t.Fatalf("light=%v: units misaligned: %q", light, line)
				}
			}
		}
		headerStyle, _, _ := strings.Cut(theme(light).heading("Limit"), "]")
		if !strings.Contains(b.String(), headerStyle+"]") {
			t.Fatal("limits header lost its background")
		}
	}
}
