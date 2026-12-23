package bookdialog

import (
	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/library"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"
	"github.com/jroimartin/gocui"
	"os"
	"path/filepath"
)

const (
	RecentsRoute   = "book-recents"
	FilesRoute     = "book-files"
	LibrariesRoute = "book-libraries"
)

func (tab BookTab) RouteName() string {
	return [...]string{RecentsRoute, FilesRoute, LibrariesRoute}[tab]
}

func IsTabRoute(name string) bool {
	return name == RecentsRoute || name == FilesRoute || name == LibrariesRoute
}

type tabState struct {
	active  bool
	message string
}

func (t *tabState) Enter()   { t.active = true }
func (t *tabState) Suspend() { t.active = false }
func (t *tabState) Resume()  { t.active = true }
func (t *tabState) Exit() {
	t.active = false
	t.message = ""
}

type BookRecentsPresenter struct {
	tabState
	Recents     []history.RecentBook
	RecentsList ui.OpenList
}

type BookFilesPresenter struct {
	tabState
	Files        []FileEntry
	FilesList    ui.OpenList
	ShowFilename bool
	FileScroll   *ui.FileScroll
	Dir          string
	FilesVisited bool
}

func (f *BookFilesPresenter) Suspend() {
	f.tabState.Suspend()
	ui.PauseFileScroll(f.FileScroll)
}

func (f *BookFilesPresenter) Exit() {
	f.tabState.Exit()
	ui.StopFileScroll(&f.FileScroll)
	f.FilesVisited = false
}

type BookLibrariesPresenter struct {
	tabState
	Registry      LibraryRegistry
	Libraries     []library.RegistryEntry
	LibrariesList ui.OpenList
}

func (d *BookDialogPresenter) tabState(tab BookTab) *tabState {
	switch tab {
	case RecentsTab:
		return &d.BookRecentsPresenter.tabState
	case FilesTab:
		return &d.BookFilesPresenter.tabState
	default:
		return &d.BookLibrariesPresenter.tabState
	}
}

func TabForRoute(name string) BookTab {
	switch name {
	case FilesRoute:
		return FilesTab
	case LibrariesRoute:
		return LibrariesTab
	default:
		return RecentsTab
	}
}

type tabPresenter interface {
	navigation.Presenter
	list() (*ui.OpenList, int)
	state() *tabState
	input(action Action, effects Actions) error
	footer(width int) string
	row(index, width int, selected bool, colors rowColors) string
	prepare(*gocui.Gui, int, int)
}

func (d *BookDialogPresenter) tab(tab BookTab) tabPresenter {
	switch tab {
	case FilesTab:
		return &d.BookFilesPresenter
	case LibrariesTab:
		return &d.BookLibrariesPresenter
	default:
		return &d.BookRecentsPresenter
	}
}

func (d *BookDialogPresenter) TabPresenter(name string) navigation.Presenter {
	return d.tab(TabForRoute(name))
}

func (r *BookRecentsPresenter) list() (*ui.OpenList, int) { return &r.RecentsList, len(r.Recents) }
func (f *BookFilesPresenter) list() (*ui.OpenList, int)   { return &f.FilesList, len(f.Files) }
func (l *BookLibrariesPresenter) list() (*ui.OpenList, int) {
	return &l.LibrariesList, len(l.Libraries)
}

func (t *tabState) state() *tabState { return t }

func moveSelection(list *ui.OpenList, count, step int) {
	list.Selected = max(0, min(list.Selected+step, count-1))
}

type Actions struct {
	InitialDirectory, WorkingDirectory string
	SwitchTab                          func(BookTab)
	Close                              func()
	OpenBook                           func(book.Location) error
	OpenLibrary                        func(library.RegistryEntry) error
}

func (d *BookDialogPresenter) Input(action Action, effects Actions) error {
	switch action {
	case DismissBookDialog:
		effects.Close()
	case NextBookTab, PreviousBookTab:
		step := 1
		if action == PreviousBookTab {
			step = -1
		}
		d.SwitchTab(step)
		d.RefreshTab(effects.InitialDirectory)
		effects.SwitchTab(d.Tab)
	case BrowseWorkingDirectory:
		d.ActivateTab(FilesTab)
		d.FilesVisited = true
		d.Browse(effects.WorkingDirectory)
		effects.SwitchTab(d.Tab)
	case NextBook, PreviousBook:
		step := 1
		if action == PreviousBook {
			step = -1
		}
		d.Move(step)
	default:
		return d.tab(d.Tab).input(action, effects)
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
	switch action {
	case SelectBook:
		if len(f.Files) == 0 {
			return nil
		}
		entry := f.Files[f.FilesList.Selected]
		if entry.Directory {
			f.Browse(entry.Path)
		} else {
			f.open(book.Location{Path: entry.Path}, effects)
		}
	case BrowseHomeDirectory:
		home, err := os.UserHomeDir()
		if err != nil {
			f.message = err.Error()
		} else {
			f.Browse(home)
		}
	case BrowseParentDirectory:
		if parent := filepath.Dir(f.Dir); f.Dir != "" && parent != f.Dir {
			f.Browse(parent)
		}
	case ToggleFileNames:
		f.ToggleFileView()
	}
	return nil
}

func (t *tabState) open(location book.Location, effects Actions) {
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
