package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"ader/internal/history"
	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const openView = "open-book"

type openList struct {
	selected, top int
}

type fileEntry struct {
	name, path string
	directory  bool
}

type bookDialog struct {
	active, fileSystem bool
	recents            []history.RecentBook
	files              []fileEntry
	recentsList        openList
	filesList          openList
	dir, message       string
}

func (r *reader) bindBookDialog(g *gocui.Gui) error {
	for _, key := range []any{
		gocui.KeyEsc, gocui.KeyTab, gocui.KeyArrowLeft, gocui.KeyArrowRight,
		gocui.KeyArrowUp, gocui.KeyArrowDown, gocui.KeyEnter,
		gocui.KeyBackspace, gocui.KeyBackspace2, 'c', 'h',
	} {
		key := key
		if err := g.SetKeybinding(openView, key, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			d := &r.opener
			switch key {
			case gocui.KeyEsc:
				return r.closeBookDialog(g)
			case gocui.KeyTab, gocui.KeyArrowLeft, gocui.KeyArrowRight:
				d.fileSystem = !d.fileSystem
				r.refreshBookTab()
			case 'c':
				d.fileSystem = true
				d.browse(r.workingDir)
			case 'h':
				if d.fileSystem {
					home, err := os.UserHomeDir()
					if err != nil {
						d.message = err.Error()
						return nil
					}
					d.browse(home)
				}
			case gocui.KeyBackspace, gocui.KeyBackspace2:
				if parent := filepath.Dir(d.dir); d.fileSystem && d.dir != "" && parent != d.dir {
					d.browse(parent)
				}
			case gocui.KeyArrowUp:
				d.move(-1)
			case gocui.KeyArrowDown:
				d.move(1)
			case gocui.KeyEnter:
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
	r.opener.active = true
	r.refreshBookTab()
	return nil
}

func (r *reader) refreshBookTab() {
	d := &r.opener
	d.message = ""
	if d.fileSystem {
		dir := d.dir
		if dir == "" {
			dir = r.initialBrowseDir()
		}
		d.browse(dir)
		return
	}
	recents, err := history.Recents()
	d.recents, d.recentsList = recents, openList{}
	if err != nil {
		d.message = err.Error()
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
	if _, err := g.SetCurrentView("status"); err != nil {
		return err
	}
	for _, name := range []string{openView, openView + "-frame"} {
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
	if d.fileSystem {
		return &d.filesList, len(d.files)
	}
	return &d.recentsList, len(d.recents)
}

func (r *reader) selectBook(g *gocui.Gui) error {
	d := &r.opener
	list, count := d.list()
	if count == 0 {
		return nil
	}
	var path string
	if d.fileSystem {
		entry := d.files[list.selected]
		if entry.directory {
			d.browse(entry.path)
			return nil
		}
		path = entry.path
	} else {
		path = d.recents[list.selected].Path
	}
	if err := r.loadBook(path); err != nil {
		d.message = err.Error()
		return nil
	}
	return r.closeBookDialog(g)
}

func (d *bookDialog) browse(path string) {
	files, err := directoryEntries(path)
	if err != nil {
		d.message = err.Error()
		return
	}
	if d.dir != path {
		d.filesList = openList{}
	}
	d.dir, d.files, d.message = path, files, ""
	d.filesList.selected = max(0, min(d.filesList.selected, len(files)-1))
}

func directoryEntries(path string) ([]fileEntry, error) {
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
		if mode.IsRegular() {
			switch strings.ToLower(filepath.Ext(entry.Name())) {
			case ".fb2", ".zip":
				books = append(books, fileEntry{name: entry.Name(), path: filename})
			}
		}
	}
	return append(directories, books...), nil
}

func (r *reader) drawBookDialog(g *gocui.Gui, theme Theme) error {
	d := &r.opener
	if !d.active {
		return nil
	}
	w, h := g.Size()
	const minHeight = 6 // Frame, tabs, two margins, and one content row.
	if w < 8 || h < minHeight {
		return r.closeBookDialog(g)
	}
	width, height := min(w, 88), min(h, max(8, h*3/4))
	x, y := (w-width)/2, (h-height)/2
	footer := " Tab Switch  Enter Open  c Launch dir"
	if d.fileSystem {
		footer += "  h Home"
	}
	view, err := dialogPane(g, openView, "[Open Book]", footer+"  Esc Close ",
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if _, err := g.SetCurrentView(openView); err != nil {
		return err
	}
	d.draw(view, theme.PageBorder)
	return nil
}

func (d *bookDialog) draw(v *gocui.View, leaderColor gocui.Attribute) {
	w, h := v.Size()
	width := w - 2
	const recentsTab, filesTab = "[Recents]", "[File System]"
	showBoth := width >= len(recentsTab+" "+filesTab)
	filesWidth := width
	if showBoth {
		filesWidth -= len(recentsTab) + 1
	}
	recents := runewidth.Truncate(recentsTab, width, "")
	files := runewidth.Truncate(filesTab, filesWidth, "")
	const pathPrefix = "[File System: "
	if pathWidth := filesWidth - len(pathPrefix) - 1; d.dir != "" && pathWidth > 0 {
		dir := displayOpenText(d.dir)
		if runewidth.StringWidth(dir) > pathWidth {
			dir = "…" + string(filepath.Separator) + displayOpenText(filepath.Base(d.dir))
		}
		files = pathPrefix + runewidth.Truncate(dir, pathWidth, "…") + "]"
	}
	files = paneCells(files)
	if showBoth {
		if d.fileSystem {
			files = highlightOpenRow(files, v.FgColor)
		} else {
			recents = highlightOpenRow(recents, v.FgColor)
		}
		fmt.Fprintf(v, " %s %s\n", recents, files)
	} else if d.fileSystem {
		fmt.Fprintln(v, " "+highlightOpenRow(files, v.FgColor))
	} else {
		fmt.Fprintln(v, " "+highlightOpenRow(recents, v.FgColor))
	}

	fmt.Fprintln(v, " ")
	rows := h - 3 // Tabs and the two margins.
	if d.message != "" {
		rows--
	}
	list, count := d.list()
	list.top = max(0, min(list.top, list.selected, count-rows), list.selected-rows+1)
	for row := 0; row < rows; row++ {
		i := list.top + row
		text := " "
		switch {
		case i < count && d.fileSystem:
			text = d.fileLine(i, width)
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
		case row == 0 && count == 0 && !d.fileSystem:
			text = runewidth.Truncate("No recent books", width, "…")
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
	name := displayOpenText(entry.name)
	if entry.directory {
		name += string(filepath.Separator)
	}
	return runewidth.Truncate(name, width, "…")
}

func recentBookColumns(recent history.RecentBook, width int) (string, string, string) {
	title := recent.Title
	if title == "" {
		title = filepath.Base(recent.Path)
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
