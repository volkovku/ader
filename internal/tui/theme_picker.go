package tui

import (
	"fmt"

	"ader/internal/history"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

type themePicker struct {
	openList
	saveFailed bool
}

const (
	themePickerView      = "themes"
	themePickerMinWidth  = 8
	themePickerMinHeight = 5 // Frame, margins, and one theme.
)

func (r *reader) activeTheme() Theme {
	if r.themePicker != nil {
		return themes[r.themePicker.selected]
	}
	return themes[r.themeIndex]
}

func (r *reader) openThemePicker(*gocui.Gui, *gocui.View) error {
	r.themePicker = &themePicker{openList: openList{selected: r.themeIndex}}
	return nil
}

func (r *reader) closeThemePicker(g *gocui.Gui) error {
	r.themePicker = nil
	if _, err := g.SetCurrentView("status"); err != nil {
		return err
	}
	return deleteDialogPane(g, themePickerView)
}

func (r *reader) bindThemePicker(g *gocui.Gui) error {
	for _, key := range []gocui.Key{gocui.KeyArrowUp, gocui.KeyArrowDown, gocui.KeyEnter, gocui.KeyEsc} {
		key := key
		if err := g.SetKeybinding(themePickerView, key, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			if r.helpOpen {
				return nil
			}
			list := r.themePicker
			switch key {
			case gocui.KeyArrowUp:
				list.selected = max(0, list.selected-1)
			case gocui.KeyArrowDown:
				list.selected = min(len(themes)-1, list.selected+1)
			case gocui.KeyEnter:
				if err := history.SaveTheme(themes[list.selected].ID); err != nil {
					list.saveFailed = true
					return nil
				}
				r.themeIndex = list.selected
				return r.closeThemePicker(g)
			case gocui.KeyEsc:
				return r.closeThemePicker(g)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) drawThemePicker(g *gocui.Gui, theme Theme) error {
	list := r.themePicker
	if list == nil {
		return nil
	}
	w, h := g.Size()
	width, height := min(38, w), min(len(themes)+4, h)
	x, y := (w-width)/2, (h-height)/2
	title := "[Themes]"
	if list.saveFailed {
		title += " Unable to save theme"
	}
	view, err := dialogPane(g, themePickerView, title, " Enter Apply  Esc Cancel ",
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if _, err := g.SetCurrentView(themePickerView); err != nil {
		return err
	}

	rows, labelWidth := height-4, width-4
	list.top = min(list.top, list.selected, len(themes)-rows)
	list.top = max(list.top, list.selected-rows+1)
	fmt.Fprintln(view, " ")
	for i := list.top; i < list.top+rows; i++ {
		label := runewidth.Truncate(themes[i].Name, labelWidth, "…")
		if i == list.selected {
			label = highlightOpenRow(runewidth.FillRight(label, labelWidth), view.FgColor)
		}
		fmt.Fprintln(view, " "+label)
	}
	return nil
}
