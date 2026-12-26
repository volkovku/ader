package tui

import (
	"image"

	"ader/internal/tui/bookdialog"
	"ader/internal/tui/booksearch"
	"ader/internal/tui/libraryui"
	"ader/internal/tui/links"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
)

// Shade the composed cells so ANSI colors, reverse video and blank areas
// follow the same rules without changing a view's stored colors.
func (r *terminalView) shadeBackdrop(g *gocui.Gui) {
	top := r.stack.Top()
	if top == nil || top.Name == readerRoute || top.Name == ThemePickerPane || top.Name == booksearch.Pane {
		return
	}
	foreground := foregroundBounds(g, top.Name)
	if foreground.Empty() {
		return
	}
	width, _ := g.Size()
	cells := termbox.CellBuffer()
	if top.Name == links.Pane {
		links.ProtectBorder(cells, width, foreground)
		return
	}
	theme := r.activeTheme()
	background := ui.XtermPalette[theme.Background-1]
	if background[1] > 127 {
		background = ui.XtermRGB{96, 96, 96}
	}
	var shades [257]termbox.Attribute
	shade := func(attr termbox.Attribute) termbox.Attribute {
		const colorMask = termbox.AttrBold - 1
		color := attr & colorMask
		if color == 0 || color > 256 {
			return attr
		}
		if shades[color] == 0 {
			rgb := ui.XtermPalette[color-1]
			for i := range rgb {
				rgb[i] = (rgb[i] + background[i]) / 2
			}
			shades[color] = termbox.Attribute(ui.NearestXtermColor(rgb) + 1)
		}
		return attr&^colorMask | shades[color]
	}
	for i := range cells {
		point := image.Pt(i%width, i/width)
		if !point.In(foreground) && !point.In(r.noticeBounds) {
			cells[i].Fg = shade(cells[i].Fg)
			cells[i].Bg = shade(cells[i].Bg)
		}
	}
}

func foregroundBounds(g *gocui.Gui, route string) image.Rectangle {
	// The chapter preview is inset within the list frame. The catalog
	// instead places the query and results frames directly adjacent.
	switch {
	case libraryui.IsSearchTab(route) || libraryui.IsGroup(route):
		return frameBounds(g, LibrarySearchPane).Union(frameBounds(g, LibraryResultsView))
	case bookdialog.IsDialogRoute(route):
		return frameBounds(g, OpenView)
	default:
		return frameBounds(g, route)
	}
}

func frameBounds(g *gocui.Gui, pane string) image.Rectangle {
	x0, y0, x1, y1, err := g.ViewPosition(pane + "-frame")
	if err != nil {
		// The compact narration prompt covers the entire terminal.
		return image.Rectangle{}
	}
	return image.Rect(x0+1, y0+1, x1, y1)
}
