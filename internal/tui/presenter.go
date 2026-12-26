package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"ader/internal/book"
	"ader/internal/bookexport"
	"ader/internal/bookfile"
	"ader/internal/history"
	"ader/internal/library"
	"ader/internal/piper"
	translationservice "ader/internal/translation"
	"ader/internal/tts"
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/bookmarks"
	"ader/internal/tui/booksearch"
	"ader/internal/tui/links"
	"ader/internal/tui/navigation"
	"ader/internal/tui/navigationmenu"
	"ader/internal/tui/reader"
	"ader/internal/tui/translation"
)

// AppPresenter coordinates reader interactions and model operations. The client
// calls its actions, snapshots, and ApplyPending on one goroutine.
type AppPresenter struct {
	HelpPresenter
	Reader
	stack                          navigation.Stack
	notify                         func(...string)
	routeView                      func(*navigation.Route) navigation.View
	bookPath, workingDir, startDir string
	lastExportDir                  string
	exporters                      []bookexport.Exporter
	exportWrites                   sync.WaitGroup
	bookLabel, version             string

	narration          narration
	session            *history.Session
	opener             bookDialog
	libraryScreen      *LibrarySearchPresenter
	libraryDirectories map[string]*library.Directory
	chapters           []chapterEntry
	chapterModal       *chapterDialog
	bookmarkModal      *bookmarks.BookmarkPresenter
	lastSearch         booksearch.Result
	back, forward      []history.Position
	bookRevision       uint64
	viewportKnown      bool
	events             presenterEvents
	themeIndex         int
	themePicker        *themePicker
	translate          translation.TranslateFunc
	translationModal   *translation.TranslationPresenter

	browserTranslationURL func(context.Context, string) (string, error)
	openBrowser           func(context.Context, string) error
	browserTranslation    *browserTranslationRequest
}

// StartupOptions describes how the reader starts.
type StartupOptions struct {
	// Exporters optionally supplies the library export formats in menu order.
	Exporters                  []bookexport.Exporter
	Path, WorkingDir, StartDir string
	Resume                     bool
	Engine                     piper.Engine
	PlayNarration              NarrationPlayer
	Speech                     tts.Options
	Translate                  translation.TranslateFunc

	// BrowserTranslationURL resolves the selected text to the URL to open.
	BrowserTranslationURL func(context.Context, string) (string, error)
	// OpenBrowser hands the URL off to the default browser.
	OpenBrowser func(context.Context, string) error
}

type ReaderState = reader.State

// NewAppPresenter opens the requested or most recent book and restores reader preferences.
func NewAppPresenter(options StartupOptions) (*AppPresenter, error) {
	var themeIDs [len(Themes)]string
	for i, theme := range Themes {
		themeIDs[i] = theme.ID
	}
	startup, err := history.ReadStartup(themeIDs[:])
	if err != nil {
		return nil, err
	}
	if startup.ThemeID == "" {
		startup.ThemeID = DefaultThemeID
	}
	translator := translationservice.NewService(translationservice.KDELanguages, nil)
	if options.Translate == nil {
		options.Translate = translator.Translate
	}
	if options.BrowserTranslationURL == nil {
		options.BrowserTranslationURL = translator.BrowserURL
	}
	if options.OpenBrowser == nil {
		options.OpenBrowser = openDefaultBrowser
	}
	r := &AppPresenter{Reader: Reader{Spread: true},
		workingDir: options.WorkingDir, startDir: options.StartDir, exporters: options.Exporters,
		version:    buildVersion(),
		themeIndex: ThemeIndexForID(startup.ThemeID),
		opener:     bookDialog{BookFilesPresenter: BookFilesPresenter{ShowFilename: startup.ShowFilename}},
		translate:  options.Translate,
		narration:  narration{Engine: options.Engine, Options: options.Speech, Play: options.PlayNarration},

		browserTranslationURL: options.BrowserTranslationURL,
		openBrowser:           options.OpenBrowser,
	}
	location := book.Location{Path: options.Path}
	if options.Resume {
		location = book.Location{Path: startup.BookPath, Member: startup.BookMember}
	}
	if !options.Resume || location.Path != "" {
		if err := r.loadBook(location); err != nil && !(options.Resume && errors.Is(err, os.ErrNotExist)) {
			return nil, err
		}
	}
	r.startNavigation()
	return r, nil
}

// Close releases the presenter's model resources.
func (r *AppPresenter) Close() {
	r.cancelBrowserTranslation()
	r.stack.Close()
	r.lastSearch = booksearch.Result{}
	r.back, r.forward = nil, nil
	r.exportWrites.Wait()
	r.events.mu.Lock()
	r.events.closed, r.events.pending, r.events.wake = true, nil, nil
	r.events.mu.Unlock()
	if r.session != nil {
		r.session.Close()
	}
	r.narration.Stop()
	r.narration.Workers.Wait()
	r.opener.StopFileScroll()
	r.opener.CancelLibraryAdd()
	if r.libraryScreen != nil {
		r.libraryScreen.CloseCatalog()
	}
}

// Resize updates the reader for the available terminal columns and rows.
func (r *AppPresenter) Resize(width, height int) {
	widthChanged := r.Width != width
	r.Width, r.Height = width, height
	r.viewportKnown = true
	r.dismissUndersizedDialogs(width, height)
	r.advanceNarrationPreview()
	revision, visible := r.ImageRevision, r.Visible
	r.Reader.Reflow(r.activeTheme())
	if widthChanged || revision != r.ImageRevision || visible != r.Visible {
		r.reflowLinks()
	}
	if search := r.bookSearch(); search != nil && revision != r.ImageRevision {
		search.Reflow()
	}
	if r.bookmarkModal != nil && revision != r.ImageRevision {
		r.bookmarkModal.Entries = r.BookmarkPassages()
	}
	if !r.Selecting() {
		r.cancelBrowserTranslation()
	}
	if r.narration.Modal() {
		r.SelectionInput(EndSelection, false)
	}
}

func (r *AppPresenter) dismissUndersizedDialogs(width, height int) {
	if !links.Fits(width, height) {
		r.Link(DismissLinks)
		r.RememberedLink = history.Bookmark{}
	}
	if !booksearch.Fits(width, height) {
		r.popRoute(booksearch.Pane)
	}
	if !navigationmenu.Fits(width, height) {
		r.popRoute(navigationmenu.Pane)
	}
	if r.libraryScreen != nil && (width < LibraryScreenMinWidth || height < LibraryScreenMinHeight) {
		r.dismissLibraryScreen()
	}
	if r.opener.Active && (width < BookDialogMinWidth || height < BookDialogMinHeight) {
		r.dismissBookDialog()
	}
	if r.bookmarkModal != nil && (width < ChapterDialogMinWidth || height < ChapterDialogMinHeight) {
		r.dismissBookmarks()
	}
	if r.chapterModal != nil && (width < ChapterDialogMinWidth || height < ChapterDialogMinHeight) {
		r.dismissChapters()
	}
	if r.themePicker != nil && (width < ThemePickerMinWidth || height < ThemePickerMinHeight) {
		r.closeThemeRoute()
	}
	if r.translationModal != nil && (width < translation.MinWidth || height < translation.MinHeight) {
		r.dismissTranslation()
	}
	if r.HelpOpen && !r.helpFitsFor(width, height) {
		r.HelpOpen = false
		r.popRoute(HelpPane)
	}
}

// TurnPage moves by one page or spread in the requested direction.
func (r *AppPresenter) TurnPage(direction int) error {
	if r.LinkState().Open {
		return nil
	}
	if r.bookSearch() != nil || r.Selecting() || r.navigationMenu() != nil || r.libraryScreen != nil || r.opener.Active || r.themePicker != nil || r.translationModal != nil ||
		r.HelpOpen || r.bookmarkModal != nil || r.chapterModal != nil || r.narration.Modal() || r.CurrentPage == 0 {
		return nil
	}
	moved, err := r.Reader.TurnPage(direction)
	if moved {
		r.narration.Stop()
	}
	return err
}

// ToggleSpread switches between single-page and spread layout.
func (r *AppPresenter) ToggleSpread() {
	if r.LinkState().Open || r.bookSearch() != nil || r.navigationMenu() != nil || r.bookmarkModal != nil {
		return
	}
	r.narration.Stop()
	r.Spread = !r.Spread
	r.Resize(r.Width, r.Height)
}

type BookDialogAction = bookdialog.Action
type BookDialogState = bookdialog.State

const (
	DismissBookDialog      = bookdialog.DismissBookDialog
	NextBook               = bookdialog.NextBook
	PreviousBook           = bookdialog.PreviousBook
	SelectBook             = bookdialog.SelectBook
	BrowseWorkingDirectory = bookdialog.BrowseWorkingDirectory
	BrowseHomeDirectory    = bookdialog.BrowseHomeDirectory
	BrowseParentDirectory  = bookdialog.BrowseParentDirectory
	ToggleFileNames        = bookdialog.ToggleFileNames
	AddFavorite            = bookdialog.AddFavorite
	ShowFavorites          = bookdialog.ShowFavorites
	NewDirectory           = bookdialog.NewDirectory
	ShowRecentBooks        = bookdialog.ShowRecentBooks
	ShowFileSystem         = bookdialog.ShowFileSystem
	ShowLibrary            = bookdialog.ShowLibrary
)

func (r *AppPresenter) Books() BookDialogState {
	return r.opener.Books()
}

// BookDialog opens or interacts with Recent books, File System, or Library.
func (r *AppPresenter) BookDialog(action BookDialogAction) error {
	rows := (bookdialog.BookDialogView{}).Rows(r.Height, r.opener.Message())
	return r.bookDialogInput(action, r.post, rows)
}

func (r *AppPresenter) bookDialogInput(action BookDialogAction, enqueue func(func()), rows int) error {
	d := &r.opener
	if r.LinkState().Open || r.bookSearch() != nil || r.navigationMenu() != nil || r.libraryScreen != nil || d.LibraryAdd != nil || r.bookmarkModal != nil || r.chapterModal != nil ||
		r.themePicker != nil || r.translationModal != nil || r.HelpOpen || r.Selecting() || r.narration.Modal() {
		return nil
	}
	switch action {
	case ShowRecentBooks, ShowFileSystem, ShowLibrary:
		if !d.Active && (!r.viewportKnown || r.Width >= BookDialogMinWidth && r.Height >= BookDialogMinHeight) {
			destinations := [...]BookDialogKind{RecentBooksDialog, FileSystemDialog, LibraryDialog}
			r.beginBookDialog(destinations[action-ShowRecentBooks])
		}
		return nil
	}
	if !d.Active {
		return nil
	}
	if r.favoriteRoute() != nil || r.directoryPrompt() != nil {
		return nil
	}
	return d.Input(action, bookdialog.Actions{
		NewDirectory:     r.openNewDirectory,
		Favorites:        r.favoriteActions(),
		Rows:             rows,
		WorkingDirectory: r.workingDir,
		Close:            r.dismissBookDialog,
		OpenBook:         r.loadBook,
		OpenLibrary:      func(entry library.RegistryEntry) error { return r.beginLibraryScreen(entry, enqueue) },
	})
}

func (r *AppPresenter) Chapters() ChapterState {
	return r.chapterModal.State(r.chapters)
}

// Chapter applies an action to the chapter modal or its search query.
func (r *AppPresenter) Chapter(action ChapterAction, character rune) error {
	if r.LinkState().Open || r.bookSearch() != nil || r.HelpOpen {
		return nil
	}
	switch action {
	case ShowChapters:
		if r.Loaded && r.navigationMenu() == nil && r.bookmarkModal == nil && r.chapterModal == nil && !r.opener.Active && r.libraryScreen == nil &&
			r.themePicker == nil && r.translationModal == nil && !r.narration.Modal() &&
			r.Width >= ChapterDialogMinWidth && r.Height >= ChapterDialogMinHeight {
			r.beginChapters()
		}
	case DismissChapters:
		r.dismissChapters()
	case PreviousChapter:
		r.chapterModal.Move(r.chapters, -1)
	case NextChapter:
		r.chapterModal.Move(r.chapters, 1)
	case PreviousChapterPage, NextChapterPage:
		r.pageChapters(action, r.Width, r.Height)
	case SelectChapter:
		if err := r.confirmChapter(); err != nil {
			return err
		}
	case EditChapterQuery, DeleteChapterQueryCharacter:
		r.chapterModal.EditQuery(r.chapters, character, action == DeleteChapterQueryCharacter)
	}
	// A later key in the same event batch must see the intervening scroll.
	if r.chapterModal != nil {
		r.chapterModal.Fit(len(r.chapters), r.chapterRows(r.Width, r.Height))
	}
	return nil
}

func (r *AppPresenter) dismissChapters() {
	if r.chapterModal != nil {
		r.chapterModal = nil
		r.HelpOpen = false
		r.stack.PopWhile(func(route *navigation.Route) bool {
			return route.Name == HelpPane || route.Name == ChapterPane
		})
	}
}
func (r *AppPresenter) loadBook(location book.Location) error {
	b, err := bookfile.OpenLocation(context.Background(), location)
	if err != nil {
		if location.Member != "" {
			return err
		}
		return fmt.Errorf("%s: %w", location.Path, err)
	}
	return r.useBook(location, b)
}

func (r *AppPresenter) useBook(location book.Location, b *book.Book) error {
	path, err := filepath.Abs(location.Path)
	if err != nil {
		return err
	}
	location.Path = path
	author := strings.Join(b.Authors, ", ")
	session, position, err := history.OpenBook(location, author, b.Title)
	if err != nil {
		return err
	}
	marks, err := session.Bookmarks()
	if err != nil {
		session.Close()
		return err
	}
	if r.session != nil {
		r.session.Close()
	}
	r.session, r.SavePosition = session, session.SavePosition
	r.narration.Stop()
	r.bookPath = path
	if r.narration.Available() {
		r.narration.Language = tts.BookLanguage(b)
	}
	r.bookLabel = bookStatusLabel(author, b.Title, LocationFallbackTitle(location))
	r.cancelBrowserTranslation()
	r.SetBook(b, position)
	r.SetBookmarks(marks)
	r.bookRevision++
	r.chapters = TocChapters(r.SourceLines, b.TOC)
	if r.viewportKnown {
		r.Resize(r.Width, r.Height)
	}
	return nil
}

// SetBook dismisses previews using the previous book's source before replacing it.
func (r *AppPresenter) SetBook(b *book.Book, position history.Position) {
	r.back, r.forward = nil, nil
	r.Link(DismissLinks)
	r.Search(DismissSearch, 0)
	r.lastSearch = booksearch.Result{}
	r.Reader.SetBook(b, position)
}

func (r *AppPresenter) goToPage(page int, position history.Position) error {
	if err := r.SetReadingPage(page, position); err != nil {
		return err
	}
	if !r.Selecting() {
		r.cancelBrowserTranslation()
	}
	r.narration.Stop()
	return nil
}
