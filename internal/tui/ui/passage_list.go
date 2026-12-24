package ui

import (
	"fmt"
	"strings"

	"github.com/jroimartin/gocui"
)

// PassageListLayout measures the common list, prompt and inset preview.
func PassageListLayout(width, height, count int, padding Padding) (rows, previewHeight int, fitted Padding) {
	interior := height - 2
	previewHeight = min(10, interior-2)
	if count == 0 || previewHeight < 4 {
		previewHeight = 0
	}
	available := interior - previewHeight - 1
	if width == 8 && height == 7 {
		padding.Bottom++
	}
	fitted = padding.Fit(width-2, available)
	return available - fitted.Top - fitted.Bottom, previewHeight, fitted
}

func DrawPassageList(v *gocui.View, viewport VerticalViewport, padding Padding, selected int, empty, prompt string, label func(int, int) string) {
	w, _ := v.Size()
	width := w - padding.Left - padding.Right
	margin := strings.Repeat(" ", padding.Left)
	fmt.Fprint(v, strings.Repeat(" \n", padding.Top))
	for row := 0; row < viewport.Rows; row++ {
		i := viewport.Top + row
		text := " "
		switch {
		case i < viewport.Count:
			text = label(i, width)
			if i == selected {
				text = AnsiText(text, v.FgColor|gocui.AttrReverse)
			}
		case viewport.Count == 0 && row == 0:
			text = TruncatePaneText(empty, width, "")
		}
		fmt.Fprintln(v, margin+PaneCells(text))
	}
	fmt.Fprint(v, strings.Repeat(" \n", padding.Bottom))
	arrows := viewport.Indicators()
	footerWidth := w - PaneTextWidth(arrows)
	margin = margin[:min(padding.Left, footerWidth)]
	promptWidth := min(width, footerWidth-len(margin))
	footer := margin + TruncatePaneText(prompt, promptWidth, "")
	fmt.Fprint(v, PaneCells(footer)+strings.Repeat(" ", footerWidth-PaneTextWidth(footer))+arrows)
}
