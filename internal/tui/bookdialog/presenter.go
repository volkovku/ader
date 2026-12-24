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

type BookDialogKind int

const (
	RecentBooksDialog BookDialogKind = iota
	FileSystemDialog
	LibraryDialog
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
	Active      bool
	Destination BookDialogKind
	LibraryAdd  *LibraryAddDialog
}

// Open prepares one independent book-opening dialog.
func (d *BookDialogPresenter) Open(destination BookDialogKind, initialDir string) {
	d.Active, d.Destination = true, destination
	d.SetMessage("")
	switch destination {
	case RecentBooksDialog:
		recents, err := history.Recents()
		d.Recents, d.RecentsList = recents, ui.OpenList{}
		if err != nil {
			d.SetMessage(err.Error())
		}
	case FileSystemDialog:
		d.Files, d.FilesList, d.Dir = nil, ui.OpenList{}, ""
		d.Browse(initialDir)
	case LibraryDialog:
		if err := d.LoadLibraries(); err != nil {
			d.SetMessage(err.Error())
		}
	}
}

func (d *BookDialogPresenter) Message() string { return d.presenter(d.Destination).state().message }

func (d *BookDialogPresenter) SetMessage(message string) {
	d.presenter(d.Destination).state().message = message
}

func (d *BookDialogPresenter) Move(step int) {
	list, count := d.List()
	moveSelection(list, count, step)
	d.SetMessage("")
}

func (d *BookDialogPresenter) List() (*ui.OpenList, int) {
	return d.presenter(d.Destination).list()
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
	DismissBookDialog Action = iota
	NextBook
	PreviousBook
	NextBookPage
	PreviousBookPage
	SelectBook
	BrowseWorkingDirectory
	BrowseHomeDirectory
	BrowseParentDirectory
	ToggleFileNames
	ShowRecentBooks
	ShowFileSystem
	ShowLibrary
)

// State describes the active book-opening dialog and selected row.
type State struct {
	Open                     bool
	Title, Selected, Message string
}

// Books returns the book dialog state.
func (d *BookDialogPresenter) Books() State {
	state := State{Open: d.Active, Message: d.Message()}
	if !d.Active {
		return state
	}
	list, count := d.List()
	state.Title = d.Destination.Title()
	switch d.Destination {
	case RecentBooksDialog:
		if count > 0 {
			recent := d.Recents[list.Selected]
			state.Selected = ui.BookLabel(recent.Author, recent.Title, LocationFallbackTitle(book.Location{Path: recent.Path, Member: recent.Member}))
		}
	case FileSystemDialog:
		if count > 0 {
			state.Selected = d.FileLabel(d.Files[list.Selected])
		}
	case LibraryDialog:
		if count > 0 {
			state.Selected = LibraryLabel(d.Libraries[list.Selected])
		}
	}
	return state
}
