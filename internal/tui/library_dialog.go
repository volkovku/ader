package tui

import (
	"ader/internal/tui/libraryui/registration"
	"github.com/jroimartin/gocui"
)

const libraryAddView = registration.Pane
const libraryAddMaxWidth = registration.MaxWidth

func (r *terminalView) bindLibraryAdd(g *gocui.Gui) error {
	return (registration.LibraryRegistrationView{}).Bind(r.routeBinder(g, libraryAddView),
		func(g *gocui.Gui) error {
			if err := r.LibraryInput(ConfirmLibraryRegistration, 0); err != nil || r.opener.LibraryAdd != nil {
				return err
			}
			return r.closeLibraryAdd(g)
		},
		func(g *gocui.Gui) error {
			if err := r.LibraryInput(CancelLibraryRegistration, 0); err != nil {
				return err
			}
			return r.closeLibraryAdd(g)
		},
	)
}

func (r *terminalView) closeLibraryAdd(g *gocui.Gui) error {
	g.Cursor = false
	if _, err := g.SetCurrentView(OpenView); err != nil {
		return err
	}
	return DeleteDialogPane(g, libraryAddView)
}

func (r *terminalView) drawLibraryAdd(g *gocui.Gui, theme Theme) error {
	if r.opener.LibraryAdd != nil {
		w, h := g.Size()
		if w < BookDialogMinWidth || h < BookDialogMinHeight {
			return r.closeBookDialog(g)
		}
	}
	return (registration.LibraryRegistrationView{}).Draw(g, theme, r.opener.LibraryAdd, func(key gocui.Key, ch rune) {
		action, ch := LibraryTextInput(key, ch)
		_ = r.LibraryInput(action, ch)
	})
}
