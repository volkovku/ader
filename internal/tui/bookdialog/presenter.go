package bookdialog

import (
	"strings"

	"ader/internal/book"
	"ader/internal/bookfile"
	"ader/internal/history"
	"ader/internal/tui/filepicker"
	"ader/internal/tui/ui"

	"golang.org/x/text/collate"
)

const OpenView = "open-book"

type BookDialogKind int

const (
	RecentBooksDialog BookDialogKind = iota
	FileSystemDialog
	LibraryDialog
)

type FileEntry = filepicker.Entry[bookMetadata]

type bookMetadata struct {
	Author, Title, Format string
	SeriesNumber          *book.SeriesNumber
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
		d.BookFilesPresenter.Open(initialDir, d.filePolicy())
	case LibraryDialog:
		if err := d.LoadLibraries(); err != nil {
			d.SetMessage(err.Error())
		}
	}
}

func (d *BookDialogPresenter) Message() string { return *d.presenter(d.Destination).diagnostic() }

func (d *BookDialogPresenter) SetMessage(message string) {
	*d.presenter(d.Destination).diagnostic() = message
}

func (d *BookDialogPresenter) Move(step int) {
	if d.Destination == FileSystemDialog {
		d.BookFilesPresenter.Move(step)
		return
	}
	list, count := d.List()
	moveSelection(list, count, step)
	d.SetMessage("")
}

func (d *BookDialogPresenter) List() (*ui.OpenList, int) {
	return d.presenter(d.Destination).list()
}

func (d *BookFilesPresenter) ToggleFileView() {
	showFilename := !d.ShowFilename
	if err := history.SaveFileView(showFilename); err != nil {
		d.Diagnostic = err.Error()
		return
	}
	d.SetFileView(showFilename)
}

func (d *BookFilesPresenter) SetFileView(showFilename bool) {
	d.ShowFilename = showFilename
	d.Resort(d.compareBooks)
}

func DirectoryEntries(path string, showFilename bool) ([]FileEntry, error) {
	d := BookFilesPresenter{ShowFilename: showFilename}
	return filepicker.ReadDirectory(path, d.filePolicy())
}

func (d *BookFilesPresenter) filePolicy() filepicker.Policy[bookMetadata] {
	return filepicker.Policy[bookMetadata]{
		Favorites: true,
		File:      readBookMetadata,
		Compare:   d.compareBooks,
	}
}

func readBookMetadata(path string) (bookMetadata, bool) {
	format := bookfile.Format(path)
	if format == "" {
		return bookMetadata{}, false
	}
	data := bookMetadata{Format: format}
	if metadata, err := bookfile.ReadMetadata(path); err == nil {
		data.Author = strings.Join(metadata.Authors, ", ")
		data.Title = metadata.Title
		data.SeriesNumber = metadata.SeriesNumber
	}
	return data, true
}

func (d *BookFilesPresenter) compareBooks(a, b FileEntry, alphabet *collate.Collator) int {
	if d.ShowFilename {
		return alphabet.CompareString(a.Name, b.Name)
	}
	if byNumber := a.Data.SeriesNumber.Compare(b.Data.SeriesNumber); byNumber != 0 {
		return byNumber
	}
	switch {
	case a.Data.Author == "" && b.Data.Author != "":
		return 1
	case a.Data.Author != "" && b.Data.Author == "":
		return -1
	}
	if byAuthor := alphabet.CompareString(a.Data.Author, b.Data.Author); byAuthor != 0 {
		return byAuthor
	}
	if byTitle := alphabet.CompareString(displayTitle(a), displayTitle(b)); byTitle != 0 {
		return byTitle
	}
	return alphabet.CompareString(a.Name, b.Name)
}

// Action describes an operation in the book dialog.
type Action uint8

const (
	DismissBookDialog      Action = Action(filepicker.Cancel)
	NextBook               Action = Action(filepicker.Next)
	PreviousBook           Action = Action(filepicker.Previous)
	NextBookPage           Action = Action(filepicker.NextPage)
	PreviousBookPage       Action = Action(filepicker.PreviousPage)
	SelectBook             Action = Action(filepicker.Select)
	BrowseWorkingDirectory Action = Action(filepicker.Launch)
	BrowseHomeDirectory    Action = Action(filepicker.Home)
	BrowseParentDirectory  Action = Action(filepicker.Parent)
	AddFavorite            Action = Action(filepicker.AddFavorite)
	ShowFavorites          Action = Action(filepicker.ShowFavorites)
	NewDirectory           Action = Action(filepicker.NewDirectory)
	ToggleFileNames        Action = NewDirectory + 1
	ShowRecentBooks               = ToggleFileNames + 1
	ShowFileSystem                = ShowRecentBooks + 1
	ShowLibrary                   = ShowFileSystem + 1
)

// State describes the active book-opening dialog and selected row.
type State struct {
	Top                      int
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
		state.Top = list.Top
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
