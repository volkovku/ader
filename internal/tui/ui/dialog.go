package ui

import (
	"fmt"
	"strings"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

type OpenList struct {
	Selected, Top int
}

// Fit keeps the selection visible and fills the last viewport when possible.
func (list *OpenList) Fit(count, rows int) {
	list.Selected = max(0, min(list.Selected, count-1))
	if rows > 0 {
		list.Top = max(0, min(list.Top, list.Selected, count-rows), list.Selected-rows+1)
	}
}

func (list *OpenList) MovePage(count, rows, direction int) {
	list.Fit(count, rows)
	list.Selected += direction * rows
	list.Top += direction * rows
	list.Fit(count, rows)
}

func DialogPane(g *gocui.Gui, name, title, footer string, x, y, w, h int, fg, bg, focus gocui.Attribute) (*gocui.View, error) {
	return InsetDialogPane(g, name, title, footer, x, y, w, h, fg, bg, focus, 0, nil)
}

// InsetDialogPane leaves padding inside the frame and can draw a scrollbar
// along the right border beside the content rows.
func InsetDialogPane(g *gocui.Gui, name, title, footer string, x, y, w, h int, fg, bg, focus gocui.Attribute, padding int, scrollbar []string) (*gocui.View, error) {
	return insetDialogPane(g, name, title, footer, x, y, w, h, fg, bg, focus, padding, padding, scrollbar)
}

// TooltipPane leaves a single column on each side of the text.
func TooltipPane(g *gocui.Gui, name, title string, x, y, w, h int, fg, bg, focus gocui.Attribute) (*gocui.View, error) {
	return insetDialogPane(g, name, title, "", x, y, w, h, fg, bg, focus, 1, 0, nil)
}

func insetDialogPane(g *gocui.Gui, name, title, footer string, x, y, w, h int, fg, bg, focus gocui.Attribute, horizontal, vertical int, scrollbar []string) (*gocui.View, error) {
	frameName := name + "-frame"
	frame, err := g.SetView(frameName, x-1, y-1, x+w, y+h)
	if err != nil && err != gocui.ErrUnknownView {
		return nil, err
	}
	frame.Frame = false
	frame.FgColor, frame.BgColor = focus, bg
	frame.Clear()
	label := TruncatePaneText(title, w-2, "")
	top := "╭" + PaneCells(label) + strings.Repeat("─", w-2-PaneTextWidth(label)) + "╮\n"
	backdrop := "│" + strings.Repeat(" ", w-2)
	var middle strings.Builder
	for row := 0; row < h-2; row++ {
		right := "│"
		if index := row - vertical; index >= 0 && index < len(scrollbar) && scrollbar[index] != "" {
			right = scrollbar[index]
			if runewidth.StringWidth(right) > 1 {
				if right == "▓" {
					right = "#"
				} else {
					right = "."
				}
			}
		}
		middle.WriteString(backdrop)
		middle.WriteString(right)
		middle.WriteByte('\n')
	}
	// Frame glyphs occupy one gocui cell each, including the horizontal rule.
	footerRunes := []rune(footer)
	footerRunes = footerRunes[:min(len(footerRunes), w-2)]
	bottom := "╰" + string(footerRunes) + strings.Repeat("─", w-2-len(footerRunes)) + "╯"
	fmt.Fprint(frame, top+middle.String()+bottom)
	if _, err := g.SetViewOnTop(frameName); err != nil {
		return nil, err
	}
	v, err := g.SetView(name, x+horizontal, y+vertical, x+w-1-horizontal, y+h-1-vertical)
	if err != nil && err != gocui.ErrUnknownView {
		return nil, err
	}
	v.Frame = false
	v.FgColor, v.BgColor = fg, bg
	v.Clear()
	return g.SetViewOnTop(name)
}

// VerticalViewport describes the visible part of a scrollable dialog.
type VerticalViewport struct {
	Rows, Top, Count int
}

// Indicators show which directions have more content, even when the thumb
// occupies the whole track in a one-row viewport.
func (v VerticalViewport) Indicators() string {
	if v.Rows <= 0 || v.Count <= v.Rows {
		return ""
	}
	up, down := "↑", "↓"
	if PaneTextWidth(up+down) > 2 {
		up, down = "^", "v"
	}
	if v.Top <= 0 {
		return down
	}
	if v.Top+v.Rows >= v.Count {
		return up
	}
	return up + down
}

// Footer reserves the right edge of the bottom border for the indicators.
func (v VerticalViewport) Footer(label string, columns int) string {
	arrows := v.Indicators()
	if arrows == "" {
		return label
	}
	room := max(0, columns-PaneTextWidth(arrows))
	if PaneTextWidth(label) > room {
		label = strings.TrimRight(label, " ")
	}
	if PaneTextWidth(label) > room {
		label = strings.TrimLeft(label, " ")
	}
	label = TruncatePaneText(label, room, "")
	return label + strings.Repeat("─", room-PaneTextWidth(label)) + arrows
}

func (v VerticalViewport) Scrollbar() []string {
	return VerticalScrollbar(v.Rows, v.Top, v.Count)
}

// VerticalScrollbar returns a track and thumb for a viewport of the given height.
func VerticalScrollbar(rows, top, count int) []string {
	if rows <= 0 {
		return nil
	}
	bar := make([]string, rows)
	if count <= rows {
		return bar
	}
	thumbHeight := max(1, rows*rows/count)
	maxTop := count - rows
	thumbTop := 0
	if maxTop > 0 {
		thumbTop = top * (rows - thumbHeight) / maxTop
	}
	for row := 0; row < rows; row++ {
		if row >= thumbTop && row < thumbTop+thumbHeight {
			bar[row] = "▓"
		} else {
			bar[row] = "░"
		}
	}
	return bar
}

func DeleteDialogPane(g *gocui.Gui, pane string) error {
	for _, name := range []string{pane, pane + "-frame"} {
		if err := g.DeleteView(name); err != nil && err != gocui.ErrUnknownView {
			return err
		}
	}
	return nil
}
