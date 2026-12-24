package ui

import (
	"fmt"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const (
	ListDialogMinWidth  = 8 // Frame, two margins, and four content cells.
	ListDialogMinHeight = 7
)

func ListDialogSize(w, h int) (width, height int) {
	return min(w, 88), min(h, max(8, h*3/4))
}

func ListDialogRows(terminalHeight int, diagnostic string) int {
	_, height := ListDialogSize(0, terminalHeight)
	rows := height - 4 // Frame and vertical padding.
	if diagnostic != "" {
		rows--
	}
	return max(0, rows)
}

// ListDialog draws a centered list with a one-cell margin and a diagnostic row.
type ListDialog struct {
	Pane, Title, Footer, Empty, Diagnostic string
	List                                   *OpenList
	Count                                  int
	Row                                    func(index, width int, selected bool) string
}

func (d ListDialog) Draw(g *gocui.Gui, theme Theme) error {
	w, h := g.Size()
	width, height := ListDialogSize(w, h)
	x, y := (w-width)/2, (h-height)/2
	rows := ListDialogRows(h, d.Diagnostic)
	d.List.Fit(d.Count, rows)
	viewport := VerticalViewport{Rows: rows, Top: d.List.Top, Count: d.Count}
	bar := append([]string{""}, viewport.Scrollbar()...)
	view, err := InsetDialogPane(g, d.Pane, d.Title, viewport.Footer(d.Footer, width-2),
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor, 0, bar)
	if err != nil {
		return err
	}
	if _, err := g.SetCurrentView(d.Pane); err != nil {
		return err
	}
	fmt.Fprintln(view, " ")
	d.DrawRows(view, rows)
	return nil
}

func (d ListDialog) DrawRows(view *gocui.View, rows int) {
	w, _ := view.Size()
	width := w - 2
	for row := 0; row < rows; row++ {
		i := d.List.Top + row
		text := " "
		switch {
		case i < d.Count:
			text = d.Row(i, width, i == d.List.Selected)
		case row == 0 && d.Count == 0:
			text = runewidth.Truncate(d.Empty, width, "…")
		}
		fmt.Fprintln(view, " "+PaneCells(text))
	}
	if d.Diagnostic != "" {
		fmt.Fprintln(view, " "+PaneCells(runewidth.Truncate(SanitizeText(d.Diagnostic), width, "…")))
	}
	fmt.Fprint(view, " ")
}
