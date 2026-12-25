package libraryui

import (
	"context"
	"unicode"

	"ader/internal/book"
	"ader/internal/library"
)

// LibraryAction describes an operation in a library or its registration form.
type LibraryAction uint8

const (
	RegisterLibrary LibraryAction = iota
	ConfirmLibraryRegistration
	CancelLibraryRegistration
	EditLibraryText
	DeleteLibraryCharacter
	NextLibraryTab
	PreviousLibraryTab
	PreviousLibraryResult
	NextLibraryResult
	SelectLibraryResult
	DismissLibrary
	LibrarySearchShortcut
	LibrarySortShortcut
	ReindexLibrary
	SaveLibraryExport
	ExportNextPage
	ExportPreviousPage
	ExportParent
	ExportLaunch
	ExportHome
	ExportLeft
	ExportRight
	ExportStart
	ExportEnd
	ExportDelete
	ExportReplace
	ExportEdit
	ExportAddFavorite
	ExportShowFavorites
	ExportNewDirectory
)

// LibraryState describes the active index, query, result list, and menus.
type LibraryState struct {
	Open, Registering, Indexing, Searching     bool
	Query, Group, Tab, Error, RegistrationName string
	Results, BookActions                       []string
	Selected, SortOrder                        string
	SelectedBookAction, SelectedSortOrder      string
	IndexProgress                              library.IndexProgress
	SortOpen                                   bool
}

// Library returns the current library interaction state.
func (s *LibrarySearchPresenter) State() LibraryState {
	state := LibraryState{}
	if s == nil {
		return state
	}
	state.Open, state.Indexing, state.Searching = true, s.Loading != nil, s.Pending
	if s.Loading != nil {
		state.IndexProgress = s.Loading.IndexProgress()
	}
	state.Query, state.Tab = s.Query, LibrarySearchModeName(s.Mode)
	if s.Group != nil {
		state.Group = s.Group.Name
	}
	for _, err := range []error{s.IndexErr, s.Results.Err, s.OpenErr} {
		if err != nil {
			state.Error = err.Error()
		}
	}
	if s.BookMode() {
		for _, entry := range s.Results.Books {
			state.Results = append(state.Results, LibraryResultLabel(entry))
		}
	} else {
		state.Results = append(state.Results, s.Results.Names...)
	}
	if index := s.Selection.Selected; index >= 0 && index < len(state.Results) {
		state.Selected = state.Results[index]
	}
	if index := int(s.Order - library.BookOrderAuthor); index >= 0 && index < len(LibrarySortOptions) {
		state.SortOrder = LibrarySortOptions[index]
	}
	state.SortOpen = s.SortMenu != nil
	if s.SortMenu != nil {
		state.SelectedSortOrder = LibrarySortOptions[s.SortMenu.SelectionIndex()]
	}
	if menu := s.BookMenu; menu != nil {
		for index := 0; index < len(menu.Items); index++ {
			state.BookActions = append(state.BookActions, menu.ActionLabel(index))
		}
		state.SelectedBookAction = menu.ActionLabel(menu.Selection.Selected)
	}
	return state
}

func (s *LibrarySearchPresenter) Input(action LibraryAction, enqueue func(func()), read func(context.Context, library.EntryID) error, dismiss func()) error {
	if s == nil {
		return nil
	}
	switch action {
	case NextLibraryTab, PreviousLibraryTab:
		if s.Group == nil && s.SortMenu == nil && s.BookMenu == nil {
			step := 1
			if action == PreviousLibraryTab {
				step = -1
			}
			if s.catalog != nil && s.catalog.navigation.SwitchTab != nil {
				s.catalog.navigation.SwitchTab(s.AdjacentTab(step, enqueue))
			} else if s.SwitchMode(step) {
				s.ScheduleSearch(enqueue)
			}
		}
	case NextLibraryResult, PreviousLibraryResult:
		step := 1
		if action == PreviousLibraryResult {
			step = -1
		}
		switch {
		case s.BookMenu != nil:
			s.BookMenu.Move(step)
		case s.SortMenu != nil:
			s.MoveSort(step)
		case s.BookMode() && !s.ResultsFocused:
			if step > 0 && s.ResultCount() > 0 {
				s.ResultsFocused = true
			}
		default:
			s.Move(step)
		}
	case SelectLibraryResult:
		if s.BookMenu != nil {
			return s.ConfirmBookMenu(enqueue, read)
		}
		if s.SortMenu != nil {
			s.DismissSort(true, enqueue)
			return nil
		}
		s.SelectResult(enqueue)
	case DismissLibrary:
		switch {
		case s.BookMenu != nil:
			s.CloseBookMenu()
		case s.SortMenu != nil:
			s.DismissSort(false, enqueue)
		case s.CloseGroup():
		default:
			dismiss()
		}
	case LibrarySortShortcut:
		s.PressSort(enqueue)
	case LibrarySearchShortcut:
		s.PressSearch(enqueue)
	case ReindexLibrary:
		if directory, ok := s.Source.(*library.Directory); ok {
			s.CancelSearch()
			s.CancelIndex()
			s.StartIndex(directory.ReindexWithProgress, enqueue)
		}
	}
	return nil
}

func (s *LibrarySearchPresenter) EditQuery(ch rune, backspace bool, enqueue func(func())) {
	if s == nil || s.SortMenu != nil || s.BookMenu != nil || (!backspace && !unicode.IsPrint(ch)) {
		return
	}
	if s.ResultsFocused {
		if !s.BookMode() {
			return
		}
		s.ResultsFocused = false
	}
	if s.EditText(ch, backspace) && enqueue != nil {
		s.ScheduleSearch(enqueue)
	}
}

func (s *LibrarySearchPresenter) SelectResult(enqueue func(func())) {
	if s == nil || s.Source == nil || s.SortMenu != nil || s.BookMenu != nil {
		return
	}
	if s.Group == nil && (s.Mode == LibrarySearchAuthors || s.Mode == LibrarySearchSeries) {
		s.OpenGroup(enqueue)
		return
	}
	if entry, ok := s.SelectedBook(); ok {
		s.StopResultScroll()
		s.BookMenu = NewLibraryBookMenu(entry)
		s.BookMenu.source = s.Source
		if s.catalog != nil && s.catalog.navigation.PushBookMenu != nil {
			s.catalog.navigation.PushBookMenu(s.BookMenu)
		}
	}
}

func (s *LibrarySearchPresenter) ConfirmBookMenu(enqueue func(func()), read func(context.Context, library.EntryID) error) error {
	menu := s.BookMenu
	selected := menu.Selection.Selected
	if selected == 0 {
		err := read(context.Background(), menu.EntryID)
		if s.BookMenu == menu {
			menu.OpenErr = s.OpenErr
		}
		return err
	}
	s.CloseBookMenu()
	if selected == 1 {
		if s.catalog != nil && s.catalog.navigation.Export != nil {
			s.catalog.navigation.Export(menu.entry, menu.source)
		}
		return nil
	}
	index := selected - 2
	if index >= 0 && index < len(menu.Destinations) {
		destination := menu.Destinations[index]
		s.EnterGroup(destination.Name, destination.Scope, enqueue)
	}
	return nil
}

func (s *LibrarySearchPresenter) OpenBook(ctx context.Context, id library.EntryID, use func(book.Location, *book.Book) error) bool {
	if s == nil || s.Source == nil {
		return false
	}
	opened, location, err := s.Source.OpenWithLocation(ctx, id)
	if err == nil {
		err = use(location, opened)
	}
	if err != nil {
		s.OpenErr = err
		return false
	}
	return true
}

func (s *LibrarySearchPresenter) PressSort(enqueue func(func())) {
	if s == nil || s.SortMenu != nil || s.BookMenu != nil {
		return
	}
	if !s.ResultsFocused || !s.BookMode() {
		s.EditQuery('s', false, enqueue)
		return
	}
	if s.ResultCount() == 0 {
		return
	}
	selected := s.Order
	if selected < library.BookOrderAuthor || selected > library.BookOrderTitle {
		selected = LibraryDefaultOrder
	}
	s.StopResultScroll()
	s.SortMenu = &LibrarySortPresenter{Selected: selected}
	if s.catalog != nil && s.catalog.navigation.PushSort != nil {
		s.catalog.navigation.PushSort(s.SortMenu)
	}
}

func (s *LibrarySearchPresenter) PressSearch(enqueue func(func())) {
	if s == nil || s.SortMenu != nil || s.BookMenu != nil {
		return
	}
	if s.ResultsFocused && s.BookMode() {
		s.ResultsFocused = false
		return
	}
	s.EditQuery('/', false, enqueue)
}

func (s *LibrarySearchPresenter) DismissSort(apply bool, enqueue func(func())) {
	menu := s.SortMenu
	s.SortMenu = nil
	s.popMenu(LibrarySortPane)
	s.StopResultScroll()
	if apply {
		s.ApplySortOrder(menu.Selected, enqueue)
	}
}

func (s *LibrarySearchPresenter) CloseBookMenu() {
	s.BookMenu = nil
	s.popMenu(LibraryBookMenuPane)
}

func (s *LibrarySearchPresenter) popMenu(name string) {
	if s.catalog != nil && s.catalog.navigation.PopMenu != nil {
		s.catalog.navigation.PopMenu(name)
	}
}
