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
	middle := "│" + strings.Repeat(" ", w-2) + "│\n"
	footer = runewidth.Truncate(footer, w-2, "")
	remaining := w - 2 - runewidth.StringWidth(footer)
	bottom := "╰" + footer + strings.Repeat("─", remaining) + "╯"
	fmt.Fprint(frame, top+strings.Repeat(middle, h-2)+bottom)
	if _, err := g.SetViewOnTop(frameName); err != nil {
		return nil, err
	}
	v, err := g.SetView(name, x, y, x+w-1, y+h-1)
	if err != nil && err != gocui.ErrUnknownView {
		return nil, err
	}
	v.Frame = false
	v.FgColor, v.BgColor = fg, bg
	v.Clear()
	return g.SetViewOnTop(name)
}

func DeleteDialogPane(g *gocui.Gui, pane string) error {
	for _, name := range []string{pane, pane + "-frame"} {
		if err := g.DeleteView(name); err != nil && err != gocui.ErrUnknownView {
			return err
		}
	}
	return nil
}
