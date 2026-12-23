package translation

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/rivo/uniseg"
)

const (
	MinWidth  = 18
	MinHeight = 5
)

type TranslationView struct {
	navigation.View
}

func (TranslationView) Draw(g *gocui.Gui, theme ui.Theme, p *TranslationPresenter) error {
	w, h := g.Size()
	width, height := min(76, w), min(20, h)
	x, y := (w-width)/2, (h-height)/2
	columns, visible := width-2, height-2
	title, footer := "[Translation]", " Esc Close "
	state := p.State()
	text := state.Result.Text
	switch {
	case state.Loading:
		text = "Translating…"
	case state.Err != nil:
		text = state.Err.Error()
		if errors.Is(state.Err, context.DeadlineExceeded) {
			text = "Translation timed out"
		}
		footer = " Esc Close · Enter Retry "
		if ui.PaneTextWidth(footer) > columns {
			footer = " ↵ Retry · Esc "
		}
	default:
		pair := ui.SanitizeText(state.Result.Source) + " → " + ui.SanitizeText(state.Result.Target)
		title += " " + pair
		if ui.PaneTextWidth(title) > columns {
			title = "[" + pair + "]"
		}
	}
	rows := translationRows(text, columns)
	if len(rows) > visible && state.Err == nil {
		footer += " ↑ / ↓ / PgUp / PgDn Scroll "
	}
	view, err := ui.DialogPane(g, TranslationPane, title, footer,
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	_, top := view.Origin()
	if err := view.SetOrigin(0, min(top, max(0, len(rows)-visible))); err != nil {
		return err
	}
	fmt.Fprint(view, strings.Join(rows, "\n"))
	g.Cursor = false
	_, err = g.SetCurrentView(TranslationPane)
	return err
}

func translationRows(text string, width int) []string {
	var rows []string
	for _, line := range strings.Split(text, "\n") {
		line = ui.SanitizeText(strings.TrimSuffix(line, "\r"))
		if line == "" {
			rows = append(rows, " ")
			continue
		}
		start, columns := 0, 0
		clusters := uniseg.NewGraphemes(line)
		for clusters.Next() {
			from, _ := clusters.Positions()
			size := ui.PaneTextWidth(clusters.Str())
			if columns > 0 && columns+size > width {
				rows = append(rows, ui.PaneCells(line[start:from]))
				start, columns = from, 0
			}
			columns += size
		}
		rows = append(rows, ui.PaneCells(line[start:]))
	}
	return rows
}

func (TranslationView) Bind(bind ui.Bind, close, retry func(*gocui.Gui, *gocui.View) error) error {
	for _, shortcut := range []struct {
		key     gocui.Key
		handler func(*gocui.Gui, *gocui.View) error
	}{
		{gocui.KeyEsc, close},
		{gocui.KeyEnter, retry},
		{gocui.KeyArrowUp, scrollTranslation(-1, false)},
		{gocui.KeyArrowDown, scrollTranslation(1, false)},
		{gocui.KeyPgup, scrollTranslation(-1, true)},
		{gocui.KeyPgdn, scrollTranslation(1, true)},
	} {
		if err := bind(TranslationPane, shortcut.key, gocui.ModNone, shortcut.handler); err != nil {
			return err
		}
	}
	return nil
}

func scrollTranslation(direction int, page bool) func(*gocui.Gui, *gocui.View) error {
	return func(_ *gocui.Gui, view *gocui.View) error {
		_, visible := view.Size()
		_, top := view.Origin()
		step := direction
		if page {
			step *= visible
		}
		return view.SetOrigin(0, min(max(0, top+step), max(0, len(view.BufferLines())-visible)))
	}
}
