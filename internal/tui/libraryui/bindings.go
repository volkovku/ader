package libraryui

import (
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

func (v LibrarySearchView) Bind(bind ui.Bind, input func(*gocui.Gui, LibraryAction) error, group bool) error {
	keys := []ui.KeyAction[LibraryAction]{
		{Key: gocui.KeyArrowUp, Action: PreviousLibraryResult},
		{Key: gocui.KeyArrowDown, Action: NextLibraryResult},
		{Key: gocui.KeyEnter, Action: SelectLibraryResult},
		{Key: gocui.KeyEsc, Action: DismissLibrary},
		{Key: gocui.KeyBackspace, Action: DeleteLibraryCharacter},
		{Key: gocui.KeyBackspace2, Action: DeleteLibraryCharacter},
		{Key: 's', Action: LibrarySortShortcut},
		{Key: '/', Action: LibrarySearchShortcut},
	}
	if !group {
		keys = append(keys,
			ui.KeyAction[LibraryAction]{Key: gocui.KeyTab, Action: NextLibraryTab},
			ui.KeyAction[LibraryAction]{Key: gocui.KeyBacktab, Action: PreviousLibraryTab},
		)
	}
	return ui.BindActions(bind, LibrarySearchPane, input, keys)
}

func (v LibraryBookMenuView) Bind(bind ui.Bind, input func(*gocui.Gui, LibraryAction) error) error {
	return bindMenu(bind, LibraryBookMenuPane, input)
}

func (v LibrarySortView) Bind(bind ui.Bind, input func(*gocui.Gui, LibraryAction) error) error {
	return bindMenu(bind, LibrarySortPane, input)
}

func bindMenu(bind ui.Bind, pane string, input func(*gocui.Gui, LibraryAction) error) error {
	return ui.BindActions(bind, pane, input, []ui.KeyAction[LibraryAction]{
		{Key: gocui.KeyArrowUp, Action: PreviousLibraryResult},
		{Key: gocui.KeyArrowDown, Action: NextLibraryResult},
		{Key: gocui.KeyEnter, Action: SelectLibraryResult},
		{Key: gocui.KeyEsc, Action: DismissLibrary},
	})
}
