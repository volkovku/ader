package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"ader/internal/book"
	"ader/internal/bookfile"
	"ader/internal/history"
	"ader/internal/library"
	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

const openView = "open-book"

type bookTab int

const (
	chaptersTab bookTab = iota
	recentsTab
	filesTab
	librariesTab
)

type openList struct {
	selected, top int
}

type fileEntry struct {
	name, path            string
	author, title, format string
	seriesNumber          *book.SeriesNumber
	directory             bool
}

type bookDialog struct {
	active        bool
	tab           bookTab
	tabs          []bookTab
	chapters      chapterDialog
	recents       []history.RecentBook
	files         []fileEntry
	recentsList   openList
	filesList     openList
	showFilename  bool
	fileScroll    *fileScroll
	dir, message  string
	registry      libraryRegistry
	libraries     []library.RegistryEntry
	librariesList openList
	libraryAdd    *libraryAddDialog
}

func (r *reader) readerKey(ch rune, handler func(*gocui.Gui, *gocui.View) error) func(*gocui.Gui, *gocui.View) error {
	return func(g *gocui.Gui, v *gocui.View) error {
		if modal := r.opener.libraryAdd; modal != nil {
			modal.edit(0, ch)
			return nil
		}
		if r.libraryScreen != nil {
			r.editLibraryScreen(0, ch, g)
			return nil
		}
		if r.themePicker != nil || r.helpOpen {
			return nil
		}
		if r.opener.active {
			if r.opener.tab == chaptersTab && r.opener.chapters.searching {
				r.opener.chapters.query += string(ch)
			}
			return nil
		}
		return handler(g, v)
	}
}

func (r *reader) bindBookDialog(g *gocui.Gui) error {
	for _, key := range []any{
		gocui.KeyEsc, gocui.KeyTab, gocui.KeyArrowLeft, gocui.KeyArrowRight,
		gocui.KeyArrowUp, gocui.KeyArrowDown, gocui.KeyEnter,
		gocui.KeyBackspace, gocui.KeyBackspace2, 'a', 'c', 'h', 'm',
	} {
		key := key
		if err := g.SetKeybinding(openView, key, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			if r.helpOpen {
				return nil
			}
			d := &r.opener
			switch key {
			case gocui.KeyEsc:
				return r.closeBookDialog(g)
			case gocui.KeyTab, gocui.KeyArrowLeft, gocui.KeyArrowRight:
				step := 1
				if key == gocui.KeyArrowLeft {
					step = -1
				}
				d.switchTab(step)
				r.refreshBookTab()
			case 'a', 'c', 'h', 'm':
				if d.tab == chaptersTab && d.chapters.searching {
					d.chapters.query += string(key.(rune))
				} else if key == 'a' {
					d.beginLibraryAdd()
					// gocui can dispatch another key before running the layout.
					return r.drawLibraryAdd(g, r.activeTheme())
				} else if key == 'c' {
					d.tab = filesTab
					d.browse(r.workingDir)
				} else if d.tab == filesTab && key == 'm' {
					d.toggleFileView()
				} else if d.tab == filesTab && key == 'h' {
					home, err := os.UserHomeDir()
					if err != nil {
						d.message = err.Error()
						return nil
					}
					d.browse(home)
				}
			case gocui.KeyBackspace, gocui.KeyBackspace2:
				if d.tab == chaptersTab {
					r.editChapterSearch(nil, key.(gocui.Key), 0, gocui.ModNone)
				} else if parent := filepath.Dir(d.dir); d.tab == filesTab && d.dir != "" && parent != d.dir {
					d.browse(parent)
				}
			case gocui.KeyArrowUp, gocui.KeyArrowDown:
				step := 1
				if key == gocui.KeyArrowUp {
					step = -1
				}
				if d.tab == chaptersTab {
					r.moveChapter(step)
				} else {
					d.move(step)
				}
			case gocui.KeyEnter:
				if d.tab == chaptersTab {
					return r.selectChapter(g)
				}
				return r.selectBook(g)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) showBookDialog(_ *gocui.Gui, _ *gocui.View) error {
	d := &r.opener
	recents, historyErr := history.Recents()
	d.recents, d.recentsList = recents, openList{}
	registryErr := d.loadLibraries()
	d.tabs = availableBookTabs(r.loaded, len(recents) > 0, len(d.libraries) > 0)
	d.active, d.tab = true, d.tabs[0]
	if r.loaded {
		d.chapters = r.initialChapterDialog()
	}
	r.refreshBookTab()
	if d.message == "" {
		if historyErr != nil {
			d.message = historyErr.Error()
		} else if registryErr != nil {
			d.message = registryErr.Error()
		}
	}
	if d.tab == chaptersTab {
		d.chapters.message = displayOpenText(d.message)
	}
	return nil
}

func availableBookTabs(hasBook, hasRecents, hasLibraries bool) []bookTab {
	var tabs []bookTab
	if hasBook {
		tabs = append(tabs, chaptersTab)
	}
	if hasRecents {
		tabs = append(tabs, recentsTab)
	}
	tabs = append(tabs, filesTab)
	if hasLibraries {
		tabs = append(tabs, librariesTab)
	}
	return tabs
}

func (d *bookDialog) switchTab(step int) {
	index := slices.Index(d.tabs, d.tab)
	d.tab = d.tabs[(index+step+len(d.tabs))%len(d.tabs)]
}

func (r *reader) refreshBookTab() {
	d := &r.opener
	d.message = ""
	if d.tab == filesTab {
		dir := d.dir
		if dir == "" {
			dir = r.initialBrowseDir()
		}
		d.browse(dir)
	}
}

func (r *reader) initialBrowseDir() string {
	if r.startDir != "" {
		return r.startDir
	}
	if r.bookPath != "" {
		return filepath.Dir(r.bookPath)
	}
	return r.workingDir
}

func (r *reader) closeBookDialog(g *gocui.Gui) error {
	if !r.opener.active {
		return nil
	}
	r.opener.active = false
	r.opener.stopFileScroll()
	if r.opener.libraryAdd != nil {
		r.opener.cancelLibraryAdd()
		g.Cursor = false
		if err := deleteDialogPane(g, libraryAddView); err != nil {
			return err
		}
	}
	if _, err := g.SetCurrentView("status"); err != nil && err != gocui.ErrUnknownView {
		return err
	}
	if err := deleteDialogPane(g, previewView); err != nil {
		return err
	}
	return deleteDialogPane(g, openView)
}

func deleteDialogPane(g *gocui.Gui, pane string) error {
	for _, name := range []string{pane, pane + "-frame"} {
		if err := g.DeleteView(name); err != nil && err != gocui.ErrUnknownView {
			return err
		}
	}
	return nil
}

func (d *bookDialog) move(step int) {
	list, count := d.list()
	list.selected = max(0, min(list.selected+step, count-1))
	d.message = ""
}

func (d *bookDialog) list() (*openList, int) {
	switch d.tab {
	case filesTab:
		return &d.filesList, len(d.files)
	case librariesTab:
		return &d.librariesList, len(d.libraries)
	}
	return &d.recentsList, len(d.recents)
}

func (r *reader) selectBook(g *gocui.Gui) error {
	d := &r.opener
	if d.tab == librariesTab {
		return r.openLibraryScreen(g)
	}
	list, count := d.list()
	if count == 0 {
		return nil
	}
	var location book.Location
	if d.tab == filesTab {
		entry := d.files[list.selected]
		if entry.directory {
			d.browse(entry.path)
			return nil
		}
		location = book.Location{Path: entry.path}
	} else {
		recent := d.recents[list.selected]
		location = book.Location{Path: recent.Path, Member: recent.Member}
	}
	if err := r.loadBook(location); err != nil {
		d.message = err.Error()
		return nil
	}
	return r.closeBookDialog(g)
}

func (d *bookDialog) browse(path string) {
	files, err := directoryEntries(path, d.showFilename)
	if err != nil {
		d.message = err.Error()
		return
	}
	if d.dir != path {
		d.filesList = openList{}
	} else if d.filesList.selected < len(d.files) {
		selectedPath := d.files[d.filesList.selected].path
		if next := slices.IndexFunc(files, func(entry fileEntry) bool { return entry.path == selectedPath }); next >= 0 {
			d.filesList.selected = next
		}
	}
	d.dir, d.files, d.message = path, files, ""
	d.filesList.selected = max(0, min(d.filesList.selected, len(files)-1))
}

func (d *bookDialog) toggleFileView() {
	showFilename := !d.showFilename
	if err := history.SaveFileView(showFilename); err != nil {
		d.message = err.Error()
		return
	}
	d.setFileView(showFilename)
}

func (d *bookDialog) setFileView(showFilename bool) {
	d.showFilename = showFilename
	d.message = ""
	d.stopFileScroll()
	if len(d.files) == 0 {
		return
	}
	selectedPath := d.files[d.filesList.selected].path
	sortFileEntries(d.files, showFilename)
	d.filesList.selected = slices.IndexFunc(d.files, func(entry fileEntry) bool { return entry.path == selectedPath })
}

func directoryEntries(path string, showFilename bool) ([]fileEntry, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var directories, books []fileEntry
	if parent := filepath.Dir(path); parent != path {
		directories = append(directories, fileEntry{name: "..", path: parent, directory: true})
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
			directories = append(directories, fileEntry{name: entry.Name(), path: filename, directory: true})
			continue
		}
		if format := bookfile.Format(filename); mode.IsRegular() && format != "" {
			entry := fileEntry{name: entry.Name(), path: filename, format: format}
			if metadata, err := bookfile.ReadMetadata(filename); err == nil {
				entry.author = strings.Join(metadata.Authors, ", ")
				entry.title = metadata.Title
				entry.seriesNumber = metadata.SeriesNumber
			}
			books = append(books, entry)
		}
	}
	files := append(directories, books...)
	sortFileEntries(files, showFilename)
	return files, nil
}

func sortFileEntries(files []fileEntry, showFilename bool) {
	firstBook := slices.IndexFunc(files, func(entry fileEntry) bool { return !entry.directory })
	if firstBook < 0 {
		firstBook = len(files)
	}
	alphabet := collate.New(language.Und, collate.IgnoreCase)
	firstDir := 0
	if firstBook > 0 && files[0].name == ".." {
		firstDir = 1
	}
	slices.SortStableFunc(files[firstDir:firstBook], func(a, b fileEntry) int {
		return alphabet.CompareString(a.name, b.name)
	})
	slices.SortStableFunc(files[firstBook:], func(a, b fileEntry) int {
		if showFilename {
			return alphabet.CompareString(a.name, b.name)
		}
		if byNumber := a.seriesNumber.Compare(b.seriesNumber); byNumber != 0 {
			return byNumber
		}
		switch {
		case a.author == "" && b.author != "":
			return 1
		case a.author != "" && b.author == "":
			return -1
		}
		if byAuthor := alphabet.CompareString(a.author, b.author); byAuthor != 0 {
			return byAuthor
		}
		if byTitle := alphabet.CompareString(a.displayTitle(), b.displayTitle()); byTitle != 0 {
			return byTitle
		}
		return alphabet.CompareString(a.name, b.name)
	})
}

const (
	bookDialogMinWidth  = 8
	bookDialogMinHeight = 7 // Frame, tabs, two margins, and two rows for chapter content.
)

func (r *reader) drawBookDialog(g *gocui.Gui, theme Theme) error {
	d := &r.opener
	if !d.active {
		return nil
	}
	w, h := g.Size()
	width, height := min(w, 88), min(h, max(8, h*3/4))
	if d.tab != filesTab {
		d.stopFileScroll()
	}
	x, y := (w-width)/2, (h-height)/2
	footer := " Tab Switch  Enter Open  c Launch dir"
	switch d.tab {
	case chaptersTab:
		footer = " Enter - Select │ / Search │ Esc - Close │ Tab Switch "
	case filesTab:
		add := " a Add library"
		if width-2 < len(add) {
			add = " a Add"
		}
		footer = add + " " + footer + "  h Home  Esc Close"
		if d.showFilename {
			footer += "  m Author/title "
		} else {
			footer += "  m Filename "
		}
	case librariesTab:
		footer = " Tab Switch  c Launch dir  Esc Close "
	default:
		footer += "  Esc Close "
	}
	view, err := dialogPane(g, openView, "[Open Book]", footer,
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	view.Editable = d.tab == chaptersTab
	view.Editor = gocui.EditorFunc(r.editChapterSearch)
	if _, err := g.SetCurrentView(openView); err != nil {
		return err
	}
	d.drawTabs(view)
	contentRows := height - 3 // Frame and tabs.
	if d.tab != chaptersTab {
		fmt.Fprintln(view, " ")
		libraryTop := d.librariesList.top
		d.drawBookList(g, view, contentRows-2, theme.PageBorder)
		if r.libraryScreen != nil {
			d.librariesList.top = libraryTop
		}
		return deleteDialogPane(g, previewView)
	}
	previewHeight := min(10, contentRows-2)
	if previewHeight < 4 {
		r.drawChapterList(view, contentRows, theme.ChapterListPadding)
		return deleteDialogPane(g, previewView)
	}
	r.drawChapterList(view, contentRows-previewHeight, theme.ChapterListPadding)
	preview, err := dialogPane(g, previewView, "[Preview]", "",
		x+1, y+2+contentRows-previewHeight, width-2, previewHeight, theme.PageText, theme.PageBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	r.drawChapterPreview(preview, theme)
	return nil
}

func (d *bookDialog) drawTabs(v *gocui.View) {
	w, _ := v.Size()
	width := w - 2
	labels := [...]string{"[Chapters]", "[Recents]", "[File System]", "[Libraries]"}
	tabs := d.tabs
	namesWidth := len(tabs) - 1
	for _, tab := range tabs {
		namesWidth += len(labels[tab])
	}
	if namesWidth > width {
		tabs = []bookTab{d.tab}
		namesWidth = len(labels[d.tab])
	}
	if pathWidth := width - namesWidth - len(": "); d.dir != "" && pathWidth > 0 {
		dir := displayOpenText(d.dir)
		if runewidth.StringWidth(dir) > pathWidth {
			dir = "…" + string(filepath.Separator) + displayOpenText(filepath.Base(d.dir))
		}
		labels[filesTab] = "[File System: " + runewidth.Truncate(dir, pathWidth, "…") + "]"
	}
	for _, tab := range tabs {
		label := paneCells(runewidth.Truncate(labels[tab], width, ""))
		if tab == d.tab {
			label = highlightOpenRow(label, v.FgColor)
		}
		fmt.Fprint(v, " "+label)
	}
	fmt.Fprintln(v)
}

func (d *bookDialog) drawBookList(g *gocui.Gui, v *gocui.View, rows int, leaderColor gocui.Attribute) {
	w, _ := v.Size()
	width := w - 2
	if d.message != "" {
		rows--
	}
	list, count := d.list()
	if d.tab == filesTab && rows > 0 && count > 0 {
		entry := d.files[list.selected]
		d.updateFileScroll(g, entry.path, d.fileLabel(entry), fileLabelWidth(width, entry.format))
	} else {
		d.stopFileScroll()
	}
	list.top = max(0, min(list.top, list.selected, count-rows), list.selected-rows+1)
	for row := 0; row < rows; row++ {
		i := list.top + row
		text := " "
		switch {
		case i < count && d.tab == filesTab:
			text = d.fileLine(i, width)
			if i == list.selected {
				text = highlightOpenRow(runewidth.FillRight(text, width), v.FgColor)
			}
		case i < count && d.tab == librariesTab:
			text = runewidth.Truncate(libraryLabel(d.libraries[i]), width, "…")
			if i == list.selected {
				text = highlightOpenRow(runewidth.FillRight(text, width), v.FgColor)
			}
		case i < count:
			title, dots, progress := recentBookColumns(d.recents[i], width)
			fg, bg := v.FgColor, v.BgColor
			if i == list.selected {
				fg, bg = bg, fg
			}
			text = fmt.Sprintf("\x1b[48;5;%dm\x1b[38;5;%dm%s\x1b[38;5;%dm%s\x1b[38;5;%dm%s\x1b[0m",
				bg-1, fg-1, title, leaderColor-1, dots, fg-1, progress)
		case row == 0 && count == 0:
			text = runewidth.Truncate("No books or folders", width, "…")
		}
		fmt.Fprintln(v, " "+paneCells(text))
	}
	if d.message != "" {
		fmt.Fprintln(v, " "+paneCells(runewidth.Truncate(displayOpenText(d.message), width, "…")))
	}
	fmt.Fprint(v, " ")
}

func (d *bookDialog) fileLine(i, width int) string {
	entry := d.files[i]
	title := d.fileLabel(entry)
	labelWidth := fileLabelWidth(width, entry.format)
	if d.fileScroll != nil && i == d.filesList.selected {
		title = runewidth.Truncate(d.fileScroll.text[d.fileScroll.offset:], labelWidth, "")
	} else if labelWidth > 0 {
		title = runewidth.Truncate(title, labelWidth, "…")
	} else {
		title = ""
	}
	if entry.format == "" {
		return title
	}
	if room := width - len(entry.format); room > 0 {
		return runewidth.FillRight(title, room) + entry.format
	}
	return runewidth.Truncate(entry.format, width, "")
}

func (d *bookDialog) fileLabel(entry fileEntry) string {
	if entry.directory {
		return displayOpenText(entry.name) + string(filepath.Separator)
	}
	if d.showFilename {
		return displayOpenText(entry.name)
	}
	title := entry.displayTitle()
	if entry.author != "" {
		title = entry.author + " · " + title
	}
	if entry.seriesNumber != nil {
		title = entry.seriesNumber.String() + " · " + title
	}
	return displayOpenText(title)
}

func fileLabelWidth(width int, format string) int {
	if format == "" {
		return width
	}
	return max(0, width-len(format)-1)
}

func (e fileEntry) displayTitle() string {
	if e.title != "" {
		return e.title
	}
	return e.name
}

func locationFallbackTitle(location book.Location) string {
	if location.Member != "" {
		if slash := strings.LastIndexByte(location.Member, '/'); slash >= 0 {
			return location.Member[slash+1:]
		}
		return location.Member
	}
	return filepath.Base(location.Path)
}

func recentBookColumns(recent history.RecentBook, width int) (string, string, string) {
	title := recent.Title
	if title == "" {
		title = locationFallbackTitle(book.Location{Path: recent.Path, Member: recent.Member})
	}
	if recent.Author != "" {
		title = recent.Author + " · " + title
	}
	progress := "—"
	if recent.ProgressPercent != nil {
		progress = strconv.FormatFloat(*recent.ProgressPercent, 'f', -1, 64) + "%"
	}
	room := width - runewidth.StringWidth(progress)
	if room < 3 {
		return strings.Repeat(" ", max(0, room)), "", runewidth.Truncate(progress, width, "")
	}
	title = runewidth.Truncate(displayOpenText(title), room-3, "")
	dots := strings.Repeat(".", room-2-runewidth.StringWidth(title))
	return title + " ", dots, " " + progress
}

func displayOpenText(text string) string {
	return strings.Map(func(ch rune) rune {
		if unicode.IsControl(ch) {
			return ' '
		}
		return ch
	}, text)
}

func highlightOpenRow(text string, color gocui.Attribute) string {
	return fmt.Sprintf("\x1b[38;5;%d;7m%s\x1b[0m", color-1, text)
}
