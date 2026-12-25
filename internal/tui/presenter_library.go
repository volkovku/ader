package tui

import (
	"context"
	"sync"

	"ader/internal/library"
	"ader/internal/tui/exportui"
	"ader/internal/tui/libraryui"
	"ader/internal/tui/navigation"
)

type presenterEvents struct {
	mu      sync.Mutex
	pending []func()
	wake    func()
	closed  bool
}

func (r *AppPresenter) post(event func()) {
	queue := &r.events
	queue.mu.Lock()
	defer queue.mu.Unlock()
	if queue.closed {
		return
	}
	queue.pending = append(queue.pending, event)
	if queue.wake != nil && len(queue.pending) == 1 {
		queue.wake()
	}
}

type ExportState = exportui.State

// Export reports the current library export interaction.
func (r *AppPresenter) Export() ExportState {
	if p := r.exportPresenter(); p != nil {
		return p.State()
	}
	return ExportState{}
}

func (r *AppPresenter) exportPresenter() *exportui.ExportPresenter {
	if top := r.stack.Find(func(route *navigation.Route) bool { return route.Name == exportui.Pane }); top != nil {
		return top.Presenter.(*exportui.ExportPresenter)
	}
	return nil
}

func (r *AppPresenter) runExportWrite(write func()) {
	r.exportWrites.Add(1)
	go func() {
		defer r.exportWrites.Done()
		write()
	}()
}

func (r *AppPresenter) beginExport(entry library.Entry, source libraryui.LibraryScreenSource) {
	origin := r.libraryScreen
	start := r.lastExportDir
	if start == "" {
		start = r.workingDir
	}
	p := exportui.New(r.exporters, entry, source, r.workingDir, start, r.post, r.runExportWrite, func() {
		r.popRoute(exportui.Pane)
	}, func(directory, filename string) {
		r.lastExportDir = directory
		origin.ShowExportNotice(filename, r.post)
	})
	p.Favorites = r.favoriteActions()
	p.NewDirectory = r.openNewDirectory
	r.pushRoute(exportui.Pane, p)
}

type LibraryAction = libraryui.LibraryAction
type LibraryState = libraryui.LibraryState

const (
	RegisterLibrary            = libraryui.RegisterLibrary
	ConfirmLibraryRegistration = libraryui.ConfirmLibraryRegistration
	CancelLibraryRegistration  = libraryui.CancelLibraryRegistration
	EditLibraryText            = libraryui.EditLibraryText
	DeleteLibraryCharacter     = libraryui.DeleteLibraryCharacter
	NextLibraryTab             = libraryui.NextLibraryTab
	PreviousLibraryTab         = libraryui.PreviousLibraryTab
	PreviousLibraryResult      = libraryui.PreviousLibraryResult
	NextLibraryResult          = libraryui.NextLibraryResult
	SelectLibraryResult        = libraryui.SelectLibraryResult
	DismissLibrary             = libraryui.DismissLibrary
	LibrarySearchShortcut      = libraryui.LibrarySearchShortcut
	LibrarySortShortcut        = libraryui.LibrarySortShortcut
	ReindexLibrary             = libraryui.ReindexLibrary
	SaveLibraryExport          = libraryui.SaveLibraryExport
	ExportLeft                 = libraryui.ExportLeft
	ExportRight                = libraryui.ExportRight
	ExportStart                = libraryui.ExportStart
	ExportEnd                  = libraryui.ExportEnd
	ExportDelete               = libraryui.ExportDelete
	ExportReplace              = libraryui.ExportReplace
	ExportEdit                 = libraryui.ExportEdit
	ExportAddFavorite          = libraryui.ExportAddFavorite
	ExportShowFavorites        = libraryui.ExportShowFavorites
	ExportNewDirectory         = libraryui.ExportNewDirectory
)

func (r *AppPresenter) Library() LibraryState {
	state := r.libraryScreen.State()
	if m := r.opener.LibraryAdd; m != nil {
		state.Registering, state.RegistrationName, state.Error = true, m.Name, m.Message
	}
	return state
}

// LibraryInput applies an operation to the active library interaction.
func (r *AppPresenter) LibraryInput(action LibraryAction, character rune) error {
	return r.libraryInput(action, character, r.post)
}

func (r *AppPresenter) libraryInput(action LibraryAction, character rune, enqueue func(func())) error {
	if r.favoriteRoute() != nil || r.directoryPrompt() != nil {
		return nil
	}
	if p := r.exportPresenter(); p != nil {
		p.Input(action, character, r.Width, r.Height)
		return nil
	}
	d := &r.opener
	switch action {
	case RegisterLibrary:
		if d.Active && !r.HelpOpen {
			if d.LibraryAdd == nil {
				d.BeginLibraryAdd()
				if d.LibraryAdd != nil {
					r.pushRoute(libraryAddView, d.LibraryAdd)
				}
			}
		}
		return nil
	case ConfirmLibraryRegistration:
		if d.SaveLibraryAdd() {
			r.popRoute(libraryAddView)
		}
		return nil
	case CancelLibraryRegistration:
		d.CancelLibraryAdd()
		r.popRoute(libraryAddView)
		return nil
	case EditLibraryText, DeleteLibraryCharacter:
		backspace := action == DeleteLibraryCharacter
		if m := d.LibraryAdd; m != nil {
			m.EditText(character, backspace)
		} else {
			r.editLibraryQuery(character, backspace, enqueue)
		}
		return nil
	}

	return r.libraryScreen.Input(action, enqueue, r.readLibraryBook, r.dismissLibraryScreen)
}

func (r *AppPresenter) editLibraryQuery(ch rune, backspace bool, enqueue func(func())) {
	r.libraryScreen.EditQuery(ch, backspace, enqueue)
}

func (r *AppPresenter) selectLibraryResult(enqueue func(func())) {
	r.libraryScreen.SelectResult(enqueue)
}

func (r *AppPresenter) confirmLibraryBookMenu(enqueue func(func())) error {
	return r.libraryScreen.ConfirmBookMenu(enqueue, r.readLibraryBook)
}

func (r *AppPresenter) readLibraryBook(ctx context.Context, id library.EntryID) error {
	if r.libraryScreen.OpenBook(ctx, id, r.useBook) {
		r.dismissLibraryScreen()
		r.dismissBookDialog()
	}
	return nil
}

func (r *AppPresenter) pressLibrarySort(enqueue func(func())) {
	r.libraryScreen.PressSort(enqueue)
}

func (r *AppPresenter) pressLibrarySearch(enqueue func(func())) {
	r.libraryScreen.PressSearch(enqueue)
}

func (r *AppPresenter) dismissLibrarySort(apply bool, enqueue func(func())) {
	r.libraryScreen.DismissSort(apply, enqueue)
}

// ApplyPending applies background results on the presenter's calling goroutine.
func (r *AppPresenter) ApplyPending() {
	queue := &r.events
	queue.mu.Lock()
	pending := queue.pending
	queue.pending = nil
	queue.mu.Unlock()
	for _, apply := range pending {
		apply()
	}
	r.advanceNarrationPreview()
}
