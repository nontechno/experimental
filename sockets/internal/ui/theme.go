package ui

import (
	"fmt"
	"io"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type palette struct {
	background, foreground, border, accent, success, field tcell.Color
	headingBackground                                      tcell.Color
	light                                                  bool
}

func theme(light bool) palette {
	if light {
		return palette{tcell.ColorWhite, tcell.ColorBlack, tcell.ColorGray, tcell.ColorNavy, tcell.ColorDarkGreen, tcell.ColorSilver, tcell.NewHexColor(0xdce6f0), true}
	}
	return palette{tcell.ColorBlack, tcell.ColorWhite, tcell.ColorWhite, tcell.ColorAqua, tcell.ColorLightGreen, tcell.ColorBlue, tcell.NewHexColor(0x203848), false}
}

func (p palette) heading(title string) string {
	return fmt.Sprintf("[#%06x:#%06x:b] %s [-:-:-]", p.accent.Hex(), p.headingBackground.Hex(), safe(title))
}

// Only translate trusted format strings, before inserting escaped process data.
func (p palette) format(format string, args ...any) string {
	if p.light {
		format = strings.NewReplacer("[aqua", "[navy", "[yellow]", "[maroon]", "[gray]", "[#505050]", "[red]", "[maroon]").Replace(format)
	}
	return fmt.Sprintf(format, args...)
}

func (p palette) fprintf(w io.Writer, format string, args ...any) {
	fmt.Fprint(w, p.format(format, args...))
}

func (v *view) applyTheme() {
	p := v.colors
	v.summary.SetBackgroundColor(p.background)
	v.summary.SetTextColor(p.foreground)
	v.footer.SetBackgroundColor(p.background)
	v.footer.SetTextColor(p.foreground)
	v.detail.SetBackgroundColor(p.background).SetBorderColor(p.border).SetTitleColor(p.accent)
	v.detail.SetTextColor(p.foreground)
	v.table.SetBackgroundColor(p.background).SetBorderColor(p.border).SetTitleColor(p.accent)
	selected := tcell.StyleDefault.Background(p.accent).Foreground(p.background)
	if !p.light {
		selected = tcell.StyleDefault.Background(tcell.ColorDarkCyan).Foreground(tcell.ColorWhite)
	}
	v.table.SetSelectedStyle(selected)
	v.filter.SetBackgroundColor(p.background)
	v.filter.SetLabelStyle(tcell.StyleDefault.Foreground(p.accent).Background(p.background)).SetFieldBackgroundColor(p.field).SetFieldTextColor(p.foreground)
}

// TextView paints only the characters of a styled heading. Extend its
// background across the visible row after layout, without padding the text
// buffer (which would wrap and disturb scrolling when the pane is resized).
func (v *view) paintSectionBackgrounds(screen tcell.Screen) {
	name, page := v.pages.GetFrontPage()
	var text *tview.TextView
	var document *detailDocument
	switch name {
	case "main":
		x, y, width, height := v.table.GetInnerRect()
		if height > 0 {
			v.paintHeadingRow(screen, x, y, width)
		}
		text = v.detail
		document = v.detailDocument
	case "overlay":
		text, _ = page.(*tview.TextView)
		document = v.overlayDocument
	}
	if text == nil {
		return
	}
	x, y, width, height := text.GetInnerRect()
	scrollRow, _ := text.GetScrollOffset()
	for row := y; row < y+height; row++ {
		if document != nil && document.headings[row-y+scrollRow] {
			v.paintHeadingRow(screen, x, row, width)
			continue
		}
		for column := x; column < x+width; column++ {
			_, _, style, _ := screen.GetContent(column, row)
			_, background, _ := style.Decompose()
			if background == v.colors.headingBackground {
				v.paintHeadingRow(screen, x, row, width)
				break
			}
		}
	}
}

func (v *view) paintHeadingRow(screen tcell.Screen, x, y, width int) {
	for column := x; column < x+width; column++ {
		main, combining, style, _ := screen.GetContent(column, y)
		screen.SetContent(column, y, main, combining, style.Background(v.colors.headingBackground))
	}
}
