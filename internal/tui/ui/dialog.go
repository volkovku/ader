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

func DialogPane(g *gocui.Gui, name, title, footer string, x, y, w, h int, fg, bg, focus gocui.Attribute) (*gocui.View, error) {
	return InsetDialogPane(g, name, title, footer, x, y, w, h, fg, bg, focus, 0, nil)
}

// InsetDialogPane leaves padding inside the frame and can draw a scrollbar
// along the right border beside the content rows.
func InsetDialogPane(g *gocui.Gui, name, title, footer string, x, y, w, h int, fg, bg, focus gocui.Attribute, padding int, scrollbar []string) (*gocui.View, error) {
	frameName := name + "-frame"
	frame, err := g.SetView(frameName, x-1, y-1, x+w, y+h)
	if err != nil && err != gocui.ErrUnknownView {
		return nil, err
	}
	frame.Frame = false
	frame.FgColor, frame.BgColor = focus, bg
	frame.Clear()
	label := runewidth.Truncate(title, w-2, "")
	top := "╭" + PaneCells(label) + strings.Repeat("─", w-2-runewidth.StringWidth(label)) + "╮\n"
	backdrop := "│" + strings.Repeat(" ", w-2)
	var middle strings.Builder
	for row := 0; row < h-2; row++ {
		right := "│"
		if index := row - padding; index >= 0 && index < len(scrollbar) && scrollbar[index] != "" {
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
	footer = runewidth.Truncate(footer, w-2, "")
	remaining := w - 2 - runewidth.StringWidth(footer)
	bottom := "╰" + footer + strings.Repeat("─", remaining) + "╯"
	fmt.Fprint(frame, top+middle.String()+bottom)
	if _, err := g.SetViewOnTop(frameName); err != nil {
		return nil, err
	}
	v, err := g.SetView(name, x+padding, y+padding, x+w-1-padding, y+h-1-padding)
	if err != nil && err != gocui.ErrUnknownView {
		return nil, err
	}
	v.Frame = false
	v.FgColor, v.BgColor = fg, bg
	v.Clear()
	return g.SetViewOnTop(name)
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
