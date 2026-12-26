package reader

import (
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

// Actions connects reader shortcuts to reader actions and other routes.
type Actions struct {
	BrowseLinks                                               func(direction int) error
	Back, Forward                                             func()
	OpenSearch                                                func(*gocui.Gui, *gocui.View) error
	RepeatSearch                                              func(direction int)
	OpenNavigation, OpenThemes, ToggleLayout, Quit, Translate func(*gocui.Gui, *gocui.View) error
	TranslateInBrowser                                        func()
	TurnPage                                                  func(int) error
	Selecting                                                 func() bool
	Select                                                    func(SelectionAction, bool)
}

// OrdinaryBindings limits reader shortcuts to normal reading.
func (*ReaderView) OrdinaryBindings(bind ui.Bind, selecting func() bool) ui.Bind {
	return func(pane string, key any, mod gocui.Modifier, handler func(*gocui.Gui, *gocui.View) error) error {
		return bind(pane, key, mod, func(g *gocui.Gui, view *gocui.View) error {
			if selecting() {
				return nil
			}
			return handler(g, view)
		})
	}
}

func (v *ReaderView) Bind(bind ui.Bind, actions Actions) error {
	ordinary := v.OrdinaryBindings(bind, actions.Selecting)
	for _, shortcut := range []struct {
		key  gocui.Key
		step int
	}{{gocui.KeyTab, 1}, {gocui.KeyBacktab, -1}} {
		step := shortcut.step
		if err := ordinary("", shortcut.key, gocui.ModNone, func(*gocui.Gui, *gocui.View) error { return actions.BrowseLinks(step) }); err != nil {
			return err
		}
	}
	for _, shortcut := range []struct {
		key    any
		action func()
	}{
		{',', actions.Back},
		{'.', actions.Forward},
	} {
		action := shortcut.action
		if err := ordinary("", shortcut.key, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
			action()
			return nil
		}); err != nil {
			return err
		}
	}
	for _, shortcut := range []struct {
		key     rune
		handler func(*gocui.Gui, *gocui.View) error
	}{
		{'o', actions.OpenNavigation},
		{'l', actions.ToggleLayout},
		{'/', actions.OpenSearch},
	} {
		if err := ordinary("", shortcut.key, gocui.ModNone, shortcut.handler); err != nil {
			return err
		}
	}
	for _, key := range []rune{'n', 'N'} {
		direction := 1
		if key == 'N' {
			direction = -1
		}
		if err := ordinary("", key, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
			actions.RepeatSearch(direction)
			return nil
		}); err != nil {
			return err
		}
	}
	if err := bind("", gocui.KeyEsc, gocui.ModNone, actions.OpenNavigation); err != nil {
		return err
	}
	if err := bind("", 'q', gocui.ModNone, func(g *gocui.Gui, view *gocui.View) error {
		if actions.Selecting() {
			return actions.OpenNavigation(g, view)
		}
		return actions.Quit(g, view)
	}); err != nil {
		return err
	}
	if err := bind("", 't', gocui.ModNone, func(g *gocui.Gui, view *gocui.View) error {
		if actions.Selecting() {
			return actions.Translate(g, view)
		}
		return actions.OpenThemes(g, view)
	}); err != nil {
		return err
	}
	if err := bind("", 'е', gocui.ModNone, func(g *gocui.Gui, view *gocui.View) error {
		if actions.Selecting() {
			return actions.Translate(g, view)
		}
		return nil
	}); err != nil {
		return err
	}
	for _, key := range []rune{'T', 'Е'} {
		if err := bind("", key, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
			if actions.Selecting() {
				actions.TranslateInBrowser()
			}
			return nil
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
