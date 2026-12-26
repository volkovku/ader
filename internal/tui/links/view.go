package links

import (
	"fmt"
	"image"
	"strings"

	"ader/internal/tui/navigation"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"github.com/nsf/termbox-go"
)

type LinkView struct {
	navigation.View
	Presenter *LinkPresenter
	Reader    *reader.ReaderPresenter
}

// ForwardShortcut excludes link controls and shortcuts exclusive to text selection.
func ForwardShortcut(key any, mod gocui.Modifier) bool {
	if mod != gocui.ModNone {
		return false
	}
	switch key {
	case 'j', 'k', 'l', ',', '.', '/', 'n', 'N', '?', 'o', 'c', 'B', 'r', 'f', 'L', 't', 'v', 's', gocui.KeySpace, gocui.KeyPgup, gocui.KeyPgdn:
		return true
	}
	return false
}

func (LinkView) Bind(bind ui.Bind, input func(Action)) error {
	for _, shortcut := range []struct {
		key    any
		action Action
	}{
		{gocui.KeyTab, Next},
		{gocui.KeyBacktab, Previous},
		{gocui.KeyEsc, Dismiss},
		{gocui.KeyArrowLeft, Dismiss},
		{gocui.KeyArrowRight, Dismiss},
		{gocui.KeyArrowUp, Dismiss},
		{gocui.KeyArrowDown, Dismiss},
		{'q', Dismiss},
		{gocui.KeyEnter, Follow},
	} {
		action := shortcut.action
		if err := bind("", shortcut.key, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
			input(action)
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func (v LinkView) Draw(g *gocui.Gui, theme ui.Theme) error {
	w, h := g.Size()
	link, index, count := v.Presenter.Selection()
	title := fmt.Sprintf(" %d/%d ", index, count)
	text := link.Text
	if message := v.Presenter.Message(); message != "" {
		text = message
	}
	var source []reader.SourceLine
	for _, line := range strings.Split(text, "\n") {
		source = append(source, reader.SourceLine{Text: ui.DisplayText(ui.SanitizeText(line))})
	}
	cells := v.Reader.LinkCells(link.Range)
	if len(cells) == 0 {
		return nil
	}
	box, rows := tooltipLayout(cells, source, len(title), w, h)
	pane, err := ui.TooltipPane(g, Pane, title, box.Min.X, box.Min.Y, box.Dx(), box.Dy(), theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if ui.PaneTextWidth("╭") > 1 {
		frame, err := g.View(Pane + "-frame")
		if err != nil {
			return err
		}
		frame.Clear()
		rule := strings.Repeat("-", box.Dx()-2)
		fmt.Fprintln(frame, "+"+title+rule[len(title):]+"+")
		for range rows {
			fmt.Fprintln(frame, "|"+strings.Repeat(" ", box.Dx()-2)+"|")
		}
		fmt.Fprint(frame, "+"+rule+"+")
	}
	fmt.Fprint(pane, ui.PaneCells(strings.Join(rows, "\n")))
	g.Cursor = false
	_, err = g.SetCurrentView(Pane)
	return err
}

// ProtectBorder clears a wide glyph whose second cell would hide the frame.
// The next redraw restores the untouched page from the reader's views.
func ProtectBorder(cells []termbox.Cell, width int, box image.Rectangle) {
	if width <= 0 || box.Min.X <= 0 || box.Min.X >= width {
		return
	}
	for y := max(0, box.Min.Y); y < min(box.Max.Y, len(cells)/width); y++ {
		cell := &cells[y*width+box.Min.X-1]
		if runewidth.RuneWidth(cell.Ch) == 2 && !runewidth.IsAmbiguousWidth(cell.Ch) {
			cell.Ch = ' '
		}
	}
}

func tooltipLayout(cells []image.Rectangle, source []reader.SourceLine, title, w, h int) (image.Rectangle, []string) {
	anchor := cells[0].Min
	bounds := cells[0]
	for _, cell := range cells[1:] {
		bounds = bounds.Union(cell)
	}
	width := min(60, w)
	rows, size := tooltipText(source, width, title, 3)
	below, above := h-bounds.Max.Y, bounds.Min.Y
	x := min(anchor.X, w-size)
	height := len(rows) + 2
	if below >= height {
		return image.Rect(x, bounds.Max.Y, x+size, bounds.Max.Y+height), rows
	}
	if above >= height {
		return image.Rect(x, above-height, x+size, above), rows
	}
	left, right := bounds.Min.X, w-bounds.Max.X
	if bounds.Dy() > 1 && max(left, right) >= title+2 {
		rows, size = tooltipText(source, min(60, max(left, right)), title, 3)
		height = len(rows) + 2
		x = bounds.Max.X
		if left > right {
			x = left - size
		}
		y := min(anchor.Y, h-height)
		return image.Rect(x, y, x+size, y+height), rows
	}
	if max(below, above) >= 3 {
		rows, size = tooltipText(source, width, title, max(below, above)-2)
		height = len(rows) + 2
		x = min(anchor.X, w-size)
		y := bounds.Max.Y
		if above > below {
			y = above - height
		}
		return image.Rect(x, y, x+size, y+height), rows
	}
	// Keep the first cell visible even when the link fills the viewport.
	height = min(height, max(h-anchor.Y-1, anchor.Y))
	rows, size = tooltipText(source, width, title, height-2)
	x = min(anchor.X, w-size)
	y := anchor.Y + 1
	if y+height > h {
		y = anchor.Y - height
	}
	return image.Rect(x, y, x+size, y+height), rows
}

func tooltipText(source []reader.SourceLine, width, title, limit int) ([]string, int) {
	lines := reader.Wrap(source, width-4, 0, 0, ui.Theme{})
	var rows []string
	size := title + 2
	for i, line := range lines[:min(limit, len(lines))] {
		text := line.Text
		if ui.PaneTextWidth(text) > width-4 || i == limit-1 && len(lines) > limit {
			// A short viewport may cut a wrapped paragraph on its second row.
			// Keep that row's wrap width so the excerpt still fills the available space.
			if line.Continues && limit < 3 && i == limit-1 {
				size = width
			}
			ellipsis := "…"
			if ui.PaneTextWidth(ellipsis) > 1 {
				ellipsis = "..."
			}
			text = ui.TruncatePaneText(text+ellipsis, width-4, ellipsis)
		}
		rows = append(rows, text)
		size = max(size, ui.PaneTextWidth(text)+4)
	}
	return rows, size
}
