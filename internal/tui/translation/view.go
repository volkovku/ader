package translation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"ader/internal/tui/navigation"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const (
	MinWidth  = 18
	MinHeight = 5
	padding   = 1
)

type TranslationView struct {
	navigation.View
	Source []reader.SourceLine
}

func (v TranslationView) Draw(g *gocui.Gui, theme ui.Theme, p *TranslationPresenter) error {
	w, h := g.Size()
	width, height := min(76, w), min(20, h)
	x, y := (w-width)/2, (h-height)/2
	frameColumns := width - 2
	columns, visible := frameColumns-2*padding, height-2-2*padding
	title, footer := "[Translation]", " Esc Close "
	state := p.State()
	text := state.Result.Text
	var rows []string
	switch {
	case state.Loading:
		text = fmt.Sprintf("%c Translating", spinnerFrames[state.SpinnerFrame])
		if ui.PaneTextWidth(text+"…") <= columns {
			text += "…"
		}
	case state.Err != nil:
		text = state.Err.Error()
		if errors.Is(state.Err, context.DeadlineExceeded) {
			text = "Translation timed out"
		}
		footer = " Esc Close · Enter Retry "
		if ui.PaneTextWidth(footer) > frameColumns {
			footer = " ↵ Retry · Esc "
		}
	default:
		pair := ui.SanitizeText(state.Result.Source) + " → " + ui.SanitizeText(state.Result.Target)
		title += " " + pair
		if ui.PaneTextWidth(title) > frameColumns {
			title = "[" + pair + "]"
		}
		rows = translationRows(text, columns, theme, v.Source, true)
	}
	if rows == nil {
		rows = translationRows(text, columns, theme, nil, false)
	}
	left, top := 0, 0
	if view, err := g.View(TranslationPane); err == nil {
		left, top = view.Origin()
	}
	top = min(top, max(0, len(rows)-visible))
	pan := panLimit(rows, columns, visible, top)
	left = min(left, pan)
	viewport := ui.VerticalViewport{Rows: visible, Top: top, Count: len(rows)}
	if !state.Loading && state.Err == nil {
		footer = translationFooter(frameColumns-ui.PaneTextWidth(viewport.Indicators()), len(rows) > visible, pan > 0)
	}
	view, err := ui.InsetDialogPane(g, TranslationPane, title, viewport.Footer(footer, frameColumns),
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor,
		padding, viewport.Scrollbar())
	if err != nil {
		return err
	}
	if err := view.SetOrigin(left, top); err != nil {
		return err
	}
	for i := top; i < min(top+visible, len(rows)); i++ {
		rows[i] = clipWideRightEdge(rows[i], left+columns)
	}
	fmt.Fprint(view, strings.Join(rows, "\n"))
	g.Cursor = false
	_, err = g.SetCurrentView(TranslationPane)
	return err
}

func translationFooter(columns int, scroll, pan bool) string {
	full, compact := " Esc Close", " Esc"
	vertical, horizontal := " · ↑/↓ / PgUp/PgDn Scroll", " · ←/→ Pan"
	shortVertical, shortHorizontal := " ↑↓ Pg↑↓", " ←→"
	// The dialog frame reserves one cell per footer rune. Use ASCII key
	// symbols when the terminal width mode counts the arrows as wide.
	if ui.PaneTextWidth("↑↓←→") > 4 {
		vertical, horizontal = " | Up/Down / PgUp/PgDn Scroll", " | Left/Right Pan"
		shortVertical, shortHorizontal = " ^v Pg^v", " <>"
	}
	if scroll {
		full, compact = full+vertical, compact+shortVertical
	}
	if pan {
		full, compact = full+horizontal, compact+shortHorizontal
	}
	if ui.PaneTextWidth(full)+1 > columns {
		return compact + " "
	}
	return full + " "
}

func panLimit(rows []string, columns, visible, top int) int {
	limit := 0
	for _, row := range rows[top:min(top+visible, len(rows))] {
		// Each rune in the encoded row occupies one gocui buffer cell.
		limit = max(limit, utf8.RuneCountInString(row)-columns)
	}
	return limit
}

// Wide runes already have a padding cell. Keep both cells in the buffer,
// but leave the last visible column empty when the padding is offscreen.
func clipWideRightEdge(row string, edge int) string {
	if len(row) <= edge {
		return row
	}
	for i, ch := range row {
		edge--
		if edge == 0 {
			if runewidth.RuneWidth(ch) == 2 {
				return row[:i] + " " + row[i+utf8.RuneLen(ch):]
			}
			break
		}
	}
	return row
}

func (TranslationView) Bind(bind ui.Bind, close, retry func(*gocui.Gui, *gocui.View) error) error {
	for _, shortcut := range []struct {
		key     gocui.Key
		handler func(*gocui.Gui, *gocui.View) error
	}{
		{gocui.KeyEsc, close},
		{gocui.KeyEnter, retry},
		{gocui.KeyArrowUp, scrollTranslation(0, -1, false)},
		{gocui.KeyArrowDown, scrollTranslation(0, 1, false)},
		{gocui.KeyPgup, scrollTranslation(0, -1, true)},
		{gocui.KeyPgdn, scrollTranslation(0, 1, true)},
		{gocui.KeyArrowLeft, scrollTranslation(-1, 0, false)},
		{gocui.KeyArrowRight, scrollTranslation(1, 0, false)},
	} {
		if err := bind(TranslationPane, shortcut.key, gocui.ModNone, shortcut.handler); err != nil {
			return err
		}
	}
	return nil
}

func scrollTranslation(dx, dy int, page bool) func(*gocui.Gui, *gocui.View) error {
	return func(_ *gocui.Gui, view *gocui.View) error {
		columns, visible := view.Size()
		left, top := view.Origin()
		rows := view.BufferLines()
		step := dy
		if page {
			step *= visible
		}
		top = min(max(0, top+step), max(0, len(rows)-visible))
		left = min(max(0, left+dx), panLimit(rows, columns, visible, top))
		return view.SetOrigin(left, top)
	}
}
