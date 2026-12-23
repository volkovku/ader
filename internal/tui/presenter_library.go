package tui

import (
	"context"
	"sync"

	"ader/internal/library"
	"ader/internal/tui/libraryui"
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
