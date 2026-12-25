package bookdialog

import (
	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/library"
	"ader/internal/tui/filepicker"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"
)

const (
	RecentsRoute   = "book-recents"
	FilesRoute     = "book-files"
	LibrariesRoute = "book-libraries"
)

func (destination BookDialogKind) RouteName() string {
	return [...]string{RecentsRoute, FilesRoute, LibrariesRoute}[destination]
}

func (destination BookDialogKind) Title() string {
	return [...]string{"Recent books", "File System", "Library"}[destination]
}

func IsDialogRoute(name string) bool {
	return name == RecentsRoute || name == FilesRoute || name == LibrariesRoute
}

type listState struct {
	active  bool
	message string
}

func (t *listState) Enter()   { t.active = true }
func (t *listState) Suspend() { t.active = false }
func (t *listState) Resume()  { t.active = true }
func (t *listState) Exit() {
	t.active = false
	t.message = ""
}

type BookRecentsPresenter struct {
	listState
	Recents     []history.RecentBook
	RecentsList ui.OpenList
}

type BookFilesPresenter struct {
	filepicker.FilePickerPresenter[bookMetadata]
	ShowFilename bool
}

type BookLibrariesPresenter struct {
	listState
	Registry      LibraryRegistry
	Libraries     []library.RegistryEntry
	LibrariesList ui.OpenList
}

func DialogForRoute(name string) BookDialogKind {
	switch name {
	case FilesRoute:
		return FileSystemDialog
	case LibrariesRoute:
		return LibraryDialog
	default:
		return RecentBooksDialog
	}
}

type listPresenter interface {
	navigation.Presenter
	list() (*ui.OpenList, int)
	diagnostic() *string
	input(action Action, effects Actions) error
	row(index, width int, selected bool, colors rowColors) string
}

func (d *BookDialogPresenter) presenter(destination BookDialogKind) listPresenter {
	switch destination {
	case FileSystemDialog:
		return &d.BookFilesPresenter
	case LibraryDialog:
		return &d.BookLibrariesPresenter
	default:
		return &d.BookRecentsPresenter
	}
}

func (d *BookDialogPresenter) PresenterForRoute(name string) navigation.Presenter {
	return d.presenter(DialogForRoute(name))
}

func (r *BookRecentsPresenter) list() (*ui.OpenList, int) { return &r.RecentsList, len(r.Recents) }
func (f *BookFilesPresenter) list() (*ui.OpenList, int)   { return &f.FilesList, len(f.Files) }
func (l *BookLibrariesPresenter) list() (*ui.OpenList, int) {
	return &l.LibrariesList, len(l.Libraries)
}

func (t *listState) diagnostic() *string          { return &t.message }
func (f *BookFilesPresenter) diagnostic() *string { return &f.Diagnostic }

func moveSelection(list *ui.OpenList, count, step int) {
	list.Selected = max(0, min(list.Selected+step, count-1))
}

type Actions struct {
	NewDirectory     func(*filepicker.NewDirectoryPresenter)
	Favorites        *filepicker.FavoriteActions
	Rows             int
	WorkingDirectory string
	Close            func()
	OpenBook         func(book.Location) error
	OpenLibrary      func(library.RegistryEntry) error
}

func (d *BookDialogPresenter) Input(action Action, effects Actions) error {
	if d.Destination == FileSystemDialog {
		return d.BookFilesPresenter.input(action, effects)
	}
	switch action {
	case DismissBookDialog:
		effects.Close()
	case NextBook, PreviousBook, NextBookPage, PreviousBookPage:
		step := 1
		if action == PreviousBook || action == PreviousBookPage {
			step = -1
		}
		rows := effects.Rows
		if d.Message() != "" {
			rows++
		}
		list, count := d.List()
		if action == NextBookPage || action == PreviousBookPage {
			list.MovePage(count, effects.Rows, step)
			d.SetMessage("")
		} else {
			d.Move(step)
		}
		list.Fit(count, rows)
	default:
		return d.presenter(d.Destination).input(action, effects)
	}
	return nil
}

func (r *BookRecentsPresenter) input(action Action, effects Actions) error {
	if action == SelectBook && len(r.Recents) != 0 {
		bookEntry := r.Recents[r.RecentsList.Selected]
		r.open(book.Location{Path: bookEntry.Path, Member: bookEntry.Member}, effects)
	}
	return nil
}

func (f *BookFilesPresenter) input(action Action, effects Actions) error {
	if action == ToggleFileNames {
		f.ToggleFileView()
		return nil
	}
	f.Input(filepicker.Action(action), filepicker.Actions{
		NewDirectory: effects.NewDirectory,
		Favorites:    effects.Favorites,
		Rows:         effects.Rows,
		LaunchDir:    effects.WorkingDirectory,
		Cancel:       effects.Close,
		OpenFile: func(path string) error {
			if err := effects.OpenBook(book.Location{Path: path}); err != nil {
				return err
			}
			effects.Close()
			return nil
		},
	})
	return nil
}

func (t *listState) open(location book.Location, effects Actions) {
	if err := effects.OpenBook(location); err != nil {
		t.message = err.Error()
	} else {
		effects.Close()
	}
}

func (l *BookLibrariesPresenter) input(action Action, effects Actions) error {
	if action == SelectBook && len(l.Libraries) != 0 {
		index := max(0, min(l.LibrariesList.Selected, len(l.Libraries)-1))
		l.message = ""
		if err := effects.OpenLibrary(l.Libraries[index]); err != nil {
			l.message = err.Error()
		}
	}
	return nil
}
