package bookdialog

import (
	"ader/internal/book"
	"ader/internal/bookfile"
	"ader/internal/history"
	"ader/internal/tui/ui"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jroimartin/gocui"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

const OpenView = "open-book"

type BookTab int

const (
	RecentsTab BookTab = iota
	FilesTab
	LibrariesTab
)

type FileEntry struct {
	Name, Path            string
	Author, Title, Format string
	SeriesNumber          *book.SeriesNumber
	Directory             bool
}

type BookDialogPresenter struct {
	BookRecentsPresenter
	BookFilesPresenter
	BookLibrariesPresenter
	Active     bool
	Tab        BookTab
	Tabs       []BookTab
	LibraryAdd *LibraryAddDialog
}

func (d *BookDialogPresenter) Open(initialDir string) {
	recents, historyErr := history.Recents()
	d.Recents, d.RecentsList = recents, ui.OpenList{}
	registryErr := d.LoadLibraries()
	d.Tabs = AvailableBookTabs(len(recents) > 0, len(d.Libraries) > 0)
	for _, tab := range d.Tabs {
		d.tabState(tab).message = ""
	}
	d.SetMessage("")
	d.FilesVisited = false
	d.Active, d.Tab = true, d.Tabs[0]
	d.RefreshTab(initialDir)
	if d.Message() == "" {
		if historyErr != nil {
			d.SetMessage(historyErr.Error())
		} else if registryErr != nil {
			d.SetMessage(registryErr.Error())
		}
	}
}

func AvailableBookTabs(hasRecents, hasLibraries bool) []BookTab {
	var tabs []BookTab
	if hasRecents {
		tabs = append(tabs, RecentsTab)
	}
	tabs = append(tabs, FilesTab)
	if hasLibraries {
		tabs = append(tabs, LibrariesTab)
	}
	return tabs
}

func (d *BookDialogPresenter) SwitchTab(step int) {
	index := slices.Index(d.Tabs, d.Tab)
	d.ActivateTab(d.Tabs[(index+step+len(d.Tabs))%len(d.Tabs)])
}

func (d *BookDialogPresenter) ActivateTab(tab BookTab) { d.Tab = tab }

func (d *BookDialogPresenter) Message() string { return d.tabState(d.Tab).message }

func (d *BookDialogPresenter) SetMessage(message string) { d.tabState(d.Tab).message = message }

func (d *BookDialogPresenter) RefreshTab(initialDir string) {
	if d.Tab == FilesTab && !d.FilesVisited {
		d.FilesVisited = true
		dir := d.Dir
		if dir == "" {
			dir = initialDir
		}
		d.Browse(dir)
	}
}

func (d *BookDialogPresenter) Move(step int) {
	list, count := d.List()
	moveSelection(list, count, step)
	d.SetMessage("")
}

func (d *BookDialogPresenter) List() (*ui.OpenList, int) {
	return d.tab(d.Tab).list()
}

func (d *BookFilesPresenter) Browse(path string) {
	files, err := DirectoryEntries(path, d.ShowFilename)
	if err != nil {
		d.message = err.Error()
		return
	}
	if d.Dir != path {
		d.FilesList = ui.OpenList{}
	} else if d.FilesList.Selected < len(d.Files) {
		selectedPath := d.Files[d.FilesList.Selected].Path
		if next := slices.IndexFunc(files, func(entry FileEntry) bool { return entry.Path == selectedPath }); next >= 0 {
			d.FilesList.Selected = next
		}
	}
	d.Dir, d.Files, d.message = path, files, ""
	d.FilesList.Selected = max(0, min(d.FilesList.Selected, len(files)-1))
}

func (d *BookFilesPresenter) ToggleFileView() {
	showFilename := !d.ShowFilename
	if err := history.SaveFileView(showFilename); err != nil {
		d.message = err.Error()
		return
	}
	d.SetFileView(showFilename)
}

func (d *BookFilesPresenter) SetFileView(showFilename bool) {
	d.ShowFilename = showFilename
	d.message = ""
	d.StopFileScroll()
	if len(d.Files) == 0 {
		return
	}
	selectedPath := d.Files[d.FilesList.Selected].Path
	SortFileEntries(d.Files, showFilename)
	d.FilesList.Selected = slices.IndexFunc(d.Files, func(entry FileEntry) bool { return entry.Path == selectedPath })
}

func DirectoryEntries(path string, showFilename bool) ([]FileEntry, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var directories, books []FileEntry
	if parent := filepath.Dir(path); parent != path {
		directories = append(directories, FileEntry{Name: "..", Path: parent, Directory: true})
	}
	for _, entry := range entries {
		filename := filepath.Join(path, entry.Name())
		mode := entry.Type()
		if mode&os.ModeSymlink != 0 {
			info, err := os.Stat(filename)
			if err != nil {
				continue
			}
			mode = info.Mode()
		}
		if mode.IsDir() {
			directories = append(directories, FileEntry{Name: entry.Name(), Path: filename, Directory: true})
			continue
		}
		if format := bookfile.Format(filename); mode.IsRegular() && format != "" {
			entry := FileEntry{Name: entry.Name(), Path: filename, Format: format}
			if metadata, err := bookfile.ReadMetadata(filename); err == nil {
				entry.Author = strings.Join(metadata.Authors, ", ")
				entry.Title = metadata.Title
				entry.SeriesNumber = metadata.SeriesNumber
			}
			books = append(books, entry)
		}
	}
	files := append(directories, books...)
	SortFileEntries(files, showFilename)
	return files, nil
}

func SortFileEntries(files []FileEntry, showFilename bool) {
	firstBook := slices.IndexFunc(files, func(entry FileEntry) bool { return !entry.Directory })
	if firstBook < 0 {
		firstBook = len(files)
	}
	alphabet := collate.New(language.Und, collate.IgnoreCase)
	firstDir := 0
	if firstBook > 0 && files[0].Name == ".." {
		firstDir = 1
	}
	slices.SortStableFunc(files[firstDir:firstBook], func(a, b FileEntry) int {
		return alphabet.CompareString(a.Name, b.Name)
	})
	slices.SortStableFunc(files[firstBook:], func(a, b FileEntry) int {
		if showFilename {
			return alphabet.CompareString(a.Name, b.Name)
		}
		if byNumber := a.SeriesNumber.Compare(b.SeriesNumber); byNumber != 0 {
			return byNumber
		}
		switch {
		case a.Author == "" && b.Author != "":
			return 1
		case a.Author != "" && b.Author == "":
			return -1
		}
		if byAuthor := alphabet.CompareString(a.Author, b.Author); byAuthor != 0 {
			return byAuthor
		}
		if byTitle := alphabet.CompareString(a.DisplayTitle(), b.DisplayTitle()); byTitle != 0 {
			return byTitle
		}
		return alphabet.CompareString(a.Name, b.Name)
	})
}

func (d *BookFilesPresenter) StopFileScroll() {
	ui.StopFileScroll(&d.FileScroll)
}

func (d *BookFilesPresenter) UpdateFileScroll(g *gocui.Gui, path, text string, width int) {
	ui.ResetFileScroll(&d.FileScroll, path, text, width)
	ui.ScheduleFileScroll(g, &d.FileScroll)
}

// Action describes an operation in the book dialog.
type Action uint8

const (
	ShowBookDialog Action = iota
	DismissBookDialog
	NextBookTab
	PreviousBookTab
	NextBook
	PreviousBook
	SelectBook
	BrowseWorkingDirectory
	BrowseHomeDirectory
	BrowseParentDirectory
	ToggleFileNames
)

// State describes the active tab and selected book dialog row.
type State struct {
	Open                   bool
	Tab, Selected, Message string
}

// Books returns the book dialog state.
func (d *BookDialogPresenter) Books() State {
	state := State{Open: d.Active, Message: d.Message()}
	if !d.Active {
		return state
	}
	list, count := d.List()
	switch d.Tab {
	case RecentsTab:
		state.Tab = "Recents"
		if count > 0 {
			recent := d.Recents[list.Selected]
			state.Selected = ui.BookLabel(recent.Author, recent.Title, LocationFallbackTitle(book.Location{Path: recent.Path, Member: recent.Member}))
		}
	case FilesTab:
		state.Tab = "File System"
		if count > 0 {
			state.Selected = d.FileLabel(d.Files[list.Selected])
		}
	case LibrariesTab:
		state.Tab = "Libraries"
		if count > 0 {
			state.Selected = LibraryLabel(d.Libraries[list.Selected])
		}
	}
	return state
}
