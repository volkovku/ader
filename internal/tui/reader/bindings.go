package reader

import (
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

// Actions connects reader shortcuts to the book, chapter, and theme routes.
type Actions struct {
	OpenBook, OpenChapters, OpenThemes, ToggleLayout, Quit func(*gocui.Gui, *gocui.View) error
	TurnPage                                               func(int) error
	Selecting                                              func() bool
	Select                                                 func(SelectionAction, bool)
}

func (v *ReaderView) Bind(bind ui.Bind, actions Actions) error {
	for _, shortcut := range []struct {
		key     rune
		handler func(*gocui.Gui, *gocui.View) error
	}{
		{'o', actions.OpenBook},
		{'c', actions.OpenChapters},
		{'t', actions.OpenThemes},
		{'l', actions.ToggleLayout},
		{'q', actions.Quit},
	} {
		handler := shortcut.handler
		if err := bind("", shortcut.key, gocui.ModNone, func(g *gocui.Gui, view *gocui.View) error {
			if actions.Selecting() {
				return nil
			}
			return handler(g, view)
		}); err != nil {
			return err
		}
	}
	for _, shortcut := range []struct {
		key       any
		step      int
		selection SelectionAction
	}{
		{gocui.KeyArrowRight, 1, SelectionRight},
		{gocui.KeyPgdn, 1, EndSelection},
		{'j', 1, EndSelection},
		{gocui.KeyArrowLeft, -1, SelectionLeft},
		{gocui.KeyPgup, -1, EndSelection},
		{'k', -1, EndSelection},
	} {
		step, selection := shortcut.step, shortcut.selection
		if err := bind("", shortcut.key, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
			if actions.Selecting() {
				if selection != EndSelection {
					actions.Select(selection, false)
				}
				return nil
			}
			return actions.TurnPage(step)
		}); err != nil {
			return err
		}
	}
	return nil
}
