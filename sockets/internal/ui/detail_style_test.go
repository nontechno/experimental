package ui

import (
	"fmt"
	"strings"
	"testing"

	"sockets/internal/discovery"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestDetailSemanticColorsAndNumbers(t *testing.T) {
	for _, light := range []bool{false, true} {
		t.Run(fmt.Sprint(light), func(t *testing.T) {
			v := newView(false, "", light)
			s := resourceFixture()
			p := s.Owners[0].Process
			p.Image = &discovery.ImageInfo{Format: "ELF", Size: 1234567, AppVersion: "v1234.5678", GoVersion: "go1.26.10", MainModule: "/tmp/1234567/[red]", BuildID: "123456abcdef", Findings: []discovery.ImageFinding{{Language: "Rust", Confidence: "inferred from symbols", Evidence: []string{"rust_evidence"}}, {Language: "Go", Confidence: "confirmed build metadata", Evidence: []string{"go_evidence"}}}, Warnings: []string{"permission denied"}}
			p.Status = map[string]string{"VmRSS": "1234567 kB", "CapEff": "000000123456abcd", "Umask": "0022"}
			p.Limits = "Limit                     Soft Limit           Hard Limit           Units\nMax open files            1048576              1048576              files\nMax cpu time              unlimited            unlimited            seconds\n"
			v.snapshot.Sockets = []discovery.Socket{s}
			v.render("")
			screen := tcell.NewSimulationScreen("UTF-8")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(160, 12)
			v.detail.SetRect(0, 0, 160, 12)
			lines := strings.Split(v.detail.GetText(true), "\n")
			check := func(token, role string) {
				t.Helper()
				for row, line := range lines {
					if at := strings.Index(line, token); at >= 0 {
						v.detail.ScrollTo(row, 0)
						v.detail.Draw(screen)
						left, top, _, _ := v.detail.GetInnerRect()
						scroll, _ := v.detail.GetScrollOffset()
						_, _, style, _ := screen.GetContent(left+tview.TaggedStringWidth(line[:at]), top+row-scroll)
						actual, _, _ := style.Decompose()
						expected := tcell.GetColor(v.colors.ink(role))
						if actual.Hex() != expected.Hex() {
							t.Fatalf("%q color=%v; want %s (%v)", token, actual, role, expected)
						}
						return
					}
				}
				t.Fatalf("missing %q", token)
			}
			check("Press s", "hint")
			check("Click a table header", "hint")
			check("Format:", "label")
			check("ELF", "value")
			check("1,234,567 bytes", "decimal")
			check("123456abcdef", "hex")
			check("123456abcd", "hex")
			check("0022", "octal")
			check("rust_evidence", "guess")
			check("go_evidence", "value")
			check("permission denied", "warning")
			check("unlimited", "warning")
			check("1,048,576", "decimal")
			text := v.detail.GetText(true)
			for _, value := range []string{"v1234.5678", "go1.26.10", "/tmp/1234567/[red]", "1,234,567 kB"} {
				if !strings.Contains(strings.Join(strings.Fields(text), " "), value) {
					t.Errorf("value changed or missing: %q", value)
				}
			}
			if p.Image.Size != 1234567 || p.Status["VmRSS"] != "1234567 kB" {
				t.Fatal("presentation mutated discovery data")
			}
		})
	}
}

func TestGroupedTableNumbersKeepSortingAndHitTargets(t *testing.T) {
	v := newView(false, "", false)
	s := resourceFixture()
	p := s.Owners[0].Process
	large, small := int64(10000), int64(2000)
	p.Files[0].Size = &large
	p.Files[1].Size = &small
	p.Files[0].Inode = 10000
	p.Files[1].Inode = 2000
	v.snapshot.Sockets = []discovery.Socket{s}
	v.render("")
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(90, 30)
	v.detail.SetRect(0, 0, 90, 30)
	d := v.detailDocument
	for _, column := range []int{6, 8} {
		clickResourceHeader(t, d, screen, "123/files", column)
		rows := resourceDataLines(t, d, "123/files")
		if !strings.Contains(rows[0], "2,000") || !strings.Contains(rows[0], "alpha") || !strings.Contains(rows[1], "10,000") {
			t.Fatalf("grouped values sorted lexically: %v", rows)
		}
	}
	clickResourceHeader(t, d, screen, "123/files", 10)
	if !strings.Contains(resourceDataLines(t, d, "123/files")[0], "alpha") {
		t.Fatal("header hit target shifted after number grouping")
	}
}

func TestDecimalGrouping(t *testing.T) {
	for input, want := range map[string]string{"0": "0", "999": "999", "1000": "1,000", "-1234567.8901": "-1,234,567.8901", "18446744073709551615": "18,446,744,073,709,551,615", "go1.26.10": "go1.26.10", "0x12345678": "0x12345678"} {
		if got := groupDecimal(input); got != want {
			t.Errorf("%s: got %s; want %s", input, got, want)
		}
	}
}
