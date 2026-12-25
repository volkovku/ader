package favorites

import (
	"strings"

	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/rivo/uniseg"
)

type FavoritesView struct {
	Covered bool
	navigation.View
	Presenter *FavoritesPresenter
}

func ListRows(terminalHeight int) int { return max(0, ui.ListDialogRows(terminalHeight, "")-1) }

func pathLabel(path string, width int) string {
	text := ui.DisplayText(ui.SanitizeText(path))
	remaining := ui.PaneTextWidth(text)
	if remaining <= width {
		return text
	}
	ellipsis := "…"
	if ui.PaneTextWidth(ellipsis) > 1 {
		ellipsis = "~"
	}
	room := width - ui.PaneTextWidth(ellipsis)
	clusters := uniseg.NewGraphemes(text)
	for clusters.Next() {
		remaining -= ui.PaneTextWidth(clusters.Str())
		_, end := clusters.Positions()
		if remaining <= room {
			return ellipsis + text[end:]
		}
	}
	return ellipsis
}

func (v FavoritesView) Draw(g *gocui.Gui, theme ui.Theme) error {
	p := v.Presenter
	w, h := g.Size()
	width, height := ui.ListDialogSize(w, h)
	rows := ListRows(h)
	list := p.OpenList
	list.Fit(len(p.paths), rows)
	viewport := ui.VerticalViewport{Rows: rows, Top: list.Top, Count: len(p.paths)}
	bar := append([]string{""}, viewport.Scrollbar()...)
	title, footer := "[Favorites]", " Enter Open  d / Delete Remove  / Search  ? Help  Esc Close "
	if width < 13 {
		title, footer = "[Favs]", "Enter Esc"
	}
	if width < 11 {
		footer = "d /Esc"
	}
	view, err := ui.InsetDialogPane(g, Pane, title, footer, (w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor, 0, bar)
	if err != nil {
		return err
	}
	if !v.Covered {
		p.OpenList = list
		if _, err := g.SetCurrentView(Pane); err != nil {
			return err
		}
		g.Cursor = false
	}
	prompt := p.Message
	if p.Searching {
		prompt = "/" + p.Query
	}
	padding := ui.Padding{Left: 1, Right: 1, Top: 1, Bottom: 1}
	ui.DrawPassageList(view, viewport, padding, list.Selected, "No favorites", ui.DisplayText(ui.SanitizeText(prompt)), func(i, width int) string {
		label := pathLabel(p.paths[i], width)
		return label + strings.Repeat(" ", width-ui.PaneTextWidth(label))
	})
	view.Editable = true
	view.Editor = gocui.EditorFunc(func(_ *gocui.View, key gocui.Key, ch rune, mod gocui.Modifier) {
		if key == gocui.KeySpace {
			ch = ' '
		}
		if mod == gocui.ModNone && ch != 0 {
			_, height := g.Size()
			p.Input(Edit, ch, ListRows(height))
		}
	})
	return nil
}

func (v FavoritesView) Bind(bind ui.Bind, input func(*gocui.Gui, Action) error) error {
	return ui.BindActions(bind, Pane, input, []ui.KeyAction[Action]{
		{Key: gocui.KeyEsc, Action: Close},
		{Key: gocui.KeyEnter, Action: Open},
		{Key: 'd', Action: RemoveCharacter},
		{Key: gocui.KeyBackspace, Action: Backspace},
		{Key: gocui.KeyBackspace2, Action: Backspace},
		{Key: gocui.KeyDelete, Action: Remove},
		{Key: gocui.KeyArrowUp, Action: Previous},
		{Key: gocui.KeyArrowDown, Action: Next},
		{Key: gocui.KeyPgup, Action: PageUp},
		{Key: gocui.KeyPgdn, Action: PageDown},
	})
}
