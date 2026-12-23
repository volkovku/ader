package themepicker

import (
	"ader/internal/history"
	"ader/internal/tui/ui"
)

type ThemePickerPresenter struct {
	ui.OpenList
	SaveFailed bool
}

const (
	ThemePickerPane      = "themes"
	ThemePickerMinWidth  = 8
	ThemePickerMinHeight = 5 // Frame, margins, and one theme.
)

// ThemeAction describes an operation in the theme picker.
type ThemeAction uint8

const (
	ShowThemes ThemeAction = iota
	PreviousTheme
	NextTheme
	ConfirmTheme
	DismissThemes
)

// ThemeState distinguishes the previewed theme from the saved choice.
type ThemeState struct {
	Open, SaveFailed  bool
	Active, Confirmed string
}

func (p *ThemePickerPresenter) Enter()   {}
func (p *ThemePickerPresenter) Suspend() {}
func (p *ThemePickerPresenter) Resume()  {}

func (p *ThemePickerPresenter) Exit() {
	p.SaveFailed = false
}

func (p *ThemePickerPresenter) Input(action ThemeAction) (closed bool) {
	switch action {
	case PreviousTheme:
		p.Selected = max(0, p.Selected-1)
	case NextTheme:
		p.Selected = min(len(ui.Themes)-1, p.Selected+1)
	case ConfirmTheme:
		if err := history.SaveTheme(ui.Themes[p.Selected].ID); err != nil {
			p.SaveFailed = true
			return false
		}
		return true
	case DismissThemes:
		return true
	}
	return false
}
