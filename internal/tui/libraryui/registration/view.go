package registration

import (
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

const Pane = "add-library"
const MaxWidth = 80

type LibraryRegistrationView struct {
	navigation.View
}

func (v LibraryRegistrationView) Draw(g *gocui.Gui, theme ui.Theme, m *LibraryRegistrationPresenter, edit func(gocui.Key, rune)) error {
	if m == nil {
		return nil
	}
	w, h := g.Size()
	width, height := min(w, MaxWidth), 7
	footer := " Enter Save  Esc Cancel "
	if width-2 < len(footer) {
		footer = " ↵ Esc"
	}
	view, err := ui.DialogPane(g, Pane, "[Add Library]", footer,
		(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	view.Editable = true
	view.Editor = gocui.EditorFunc(func(_ *gocui.View, key gocui.Key, ch rune, _ gocui.Modifier) {
		edit(key, ch)
	})
	if err := m.DrawForm(view); err != nil {
		return err
	}
	ui.ScheduleFileScroll(g, &m.PathScroll)
	_, err = g.SetCurrentView(Pane)
	g.Cursor = err == nil
	return err
}

func (v LibraryRegistrationView) Bind(bind ui.Bind, confirm, cancel func(*gocui.Gui) error) error {
	if err := bind(Pane, gocui.KeyEnter, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
		return confirm(g)
	}); err != nil {
		return err
	}
	return bind(Pane, gocui.KeyEsc, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
		return cancel(g)
	})
}
