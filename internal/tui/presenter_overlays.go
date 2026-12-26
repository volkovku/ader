package tui

import (
	"ader/internal/tui/bookmarks"
	"ader/internal/tui/favorites"
)

// ThemePicker applies a theme picker action.
func (r *AppPresenter) ThemePicker(action ThemeAction) {
	if r.LinkState().Open || r.bookSearch() != nil || r.navigationMenu() != nil || r.HelpOpen || r.narration.Modal() || r.Selecting() || r.translationModal != nil {
		return
	}
	list := r.themePicker
	if action == ShowThemes {
		if list == nil && !r.opener.Active && r.bookmarkModal == nil && r.chapterModal == nil && r.libraryScreen == nil &&
			r.Width >= ThemePickerMinWidth && r.Height >= ThemePickerMinHeight {
			r.themePicker = &themePicker{OpenList: OpenList{Selected: r.themeIndex}}
			r.pushRoute(ThemePickerPane, r.themePicker)
		}
		return
	}
	if list == nil {
		return
	}
	if list.Input(action) {
		if action == ConfirmTheme {
			r.themeIndex = list.Selected
		}
		r.closeThemeRoute()
	}
	if action == ConfirmTheme && list.SaveFailed && r.themePicker != nil {
		return
	}
	r.Resize(r.Width, r.Height)
}

// Themes returns the current theme and theme picker state.
func (r *AppPresenter) Themes() ThemeState {
	return ThemeState{
		Open:       r.themePicker != nil,
		SaveFailed: r.themePicker != nil && r.themePicker.SaveFailed,
		Active:     r.activeTheme().ID,
		Confirmed:  Themes[r.themeIndex].ID,
	}
}

// HelpInput applies a shortcut list action.
func (r *AppPresenter) HelpInput(action HelpAction) {
	r.helpInput(action, r.post)
}

func (r *AppPresenter) helpInput(action HelpAction, enqueue func(func())) {
	if top := r.stack.Top(); top != nil && (top.Name == bookmarks.DeletePane || top.Name == favorites.RemovePane || r.directoryPrompt() != nil) {
		return
	}
	if r.LinkState().Open || r.bookSearch() != nil || r.navigationMenu() != nil || r.narration.Modal() || r.translationModal != nil {
		return
	}
	if action == ToggleHelp && r.favoriteRoute() == nil && (r.libraryScreen != nil || r.opener.LibraryAdd != nil) {
		_ = r.libraryInput(EditLibraryText, '?', enqueue)
		return
	}
	wasOpen := r.HelpOpen
	r.HelpPresenter.Input(action, r.helpFitsFor(r.Width, r.Height))
	if !wasOpen && r.HelpOpen {
		r.pushRoute(HelpPane, &r.HelpPresenter)
	} else if wasOpen && !r.HelpOpen {
		r.popRoute(HelpPane)
	}
}

// Help returns the visible shortcut list title, or an empty string when closed.
func (r *AppPresenter) Help() string {
	if r.HelpOpen {
		title, _ := r.helpContent()
		return title
	}
	return ""
}

func (r *AppPresenter) SelectionInput(action SelectionAction, extend bool) {
	if r.LinkState().Open || r.bookSearch() != nil || r.HelpOpen && action != EndSelection {
		return
	}
	if action == StartSelection && (r.navigationMenu() != nil || r.opener.Active || r.libraryScreen != nil || r.bookmarkModal != nil || r.chapterModal != nil ||
		r.themePicker != nil || r.translationModal != nil || r.narration.Modal()) {
		return
	}
	page := r.CurrentPage
	if r.Reader.SelectionInput(action, extend, r.activeTheme()) {
		r.cancelBrowserTranslation()
	}
	if r.CurrentPage != page {
		r.narration.Stop()
	}
}

func (r *AppPresenter) Selection() SelectionState {
	return r.Reader.Selection(r.activeTheme())
}
