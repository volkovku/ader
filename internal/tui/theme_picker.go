package tui

import (
	"ader/internal/tui/themepicker"
	"github.com/jroimartin/gocui"
)

func (r *AppPresenter) activeTheme() Theme {
	if r.themePicker != nil {
		return Themes[r.themePicker.Selected]
	}
	return Themes[r.themeIndex]
}

func (r *terminalView) openThemePicker(g *gocui.Gui, _ *gocui.View) error {
	r.Width, r.Height = g.Size()
	r.ThemePicker(ShowThemes)
	return nil
}

func (r *terminalView) clearThemePicker(g *gocui.Gui) error {
	if _, err := g.SetCurrentView("status"); err != nil {
		return err
	}
	return DeleteDialogPane(g, ThemePickerPane)
}

type themePicker = themepicker.ThemePickerPresenter
type ThemeAction = themepicker.ThemeAction
type ThemeState = themepicker.ThemeState

const ThemePickerPane = themepicker.ThemePickerPane
const ThemePickerMinWidth = themepicker.ThemePickerMinWidth
const ThemePickerMinHeight = themepicker.ThemePickerMinHeight
const ShowThemes = themepicker.ShowThemes
const PreviousTheme = themepicker.PreviousTheme
const NextTheme = themepicker.NextTheme
const ConfirmTheme = themepicker.ConfirmTheme
const DismissThemes = themepicker.DismissThemes

func (r *terminalView) bindThemePicker(g *gocui.Gui) error {
	return (themepicker.ThemePickerView{}).Bind(r.routeBinder(g, ThemePickerPane), func(g *gocui.Gui, action ThemeAction) error {
		if r.themePicker == nil {
			return nil
		}
		r.ThemePicker(action)
		if r.themePicker == nil {
			return r.clearThemePicker(g)
		}
		return nil
	})
}

func (r *terminalView) drawThemePicker(g *gocui.Gui, theme Theme) error {
	return (themepicker.ThemePickerView{}).Draw(g, theme, r.themePicker)
}
