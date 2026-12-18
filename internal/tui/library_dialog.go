package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"ader/internal/library"
	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"golang.org/x/text/unicode/norm"
)

const libraryAddView = "add-library"
const libraryAddMaxWidth = 80

type libraryRegistry interface {
	Add(ctx context.Context, path, name string) error
	List(ctx context.Context) ([]library.RegistryEntry, error)
}

type libraryAddDialog struct {
	path, name, message string
	pathScroll          *fileScroll
}

func (d *bookDialog) loadLibraries() error {
	d.libraries, d.librariesList = nil, openList{}
	if err := d.ensureRegistry(); err != nil {
		return err
	}
	entries, err := d.registry.List(context.Background())
	if err != nil {
		return err
	}
	d.libraries = slices.Clone(entries)
	d.sortLibraries()
	return nil
}

func (d *bookDialog) ensureRegistry() error {
	if d.registry == nil {
		registry, err := library.NewRegistry()
		if err != nil {
			return err
		}
		d.registry = registry
	}
	return nil
}

func (d *bookDialog) sortLibraries() {
	slices.SortFunc(d.libraries, func(a, b library.RegistryEntry) int {
		if byLabel := strings.Compare(libraryLabel(a), libraryLabel(b)); byLabel != 0 {
			return byLabel
		}
		return strings.Compare(a.Path, b.Path)
	})
}

func (d *bookDialog) beginLibraryAdd() {
	if d.tab != filesTab || d.libraryAdd != nil {
		return
	}
	if d.dir == "" {
		d.message = "No current directory"
		return
	}
	path, err := filepath.Abs(d.dir)
	if err != nil {
		d.message = fmt.Sprintf("Resolve current directory: %v", err)
		return
	}
	d.message = ""
	d.libraryAdd = &libraryAddDialog{path: path}
}

func (d *bookDialog) cancelLibraryAdd() {
	if d.libraryAdd != nil {
		stopFileScroll(&d.libraryAdd.pathScroll)
		d.libraryAdd = nil
	}
}

func (d *bookDialog) saveLibraryAdd() bool {
	m := d.libraryAdd
	if m == nil {
		return false
	}
	if err := d.ensureRegistry(); err != nil {
		m.message = err.Error()
		return false
	}
	if err := d.registry.Add(context.Background(), m.path, m.name); err != nil {
		m.message = err.Error()
		return false
	}
	d.libraries = append(d.libraries, library.RegistryEntry{Path: m.path, Name: m.name})
	d.sortLibraries()
	if !slices.Contains(d.tabs, librariesTab) {
		d.tabs = append(d.tabs, librariesTab)
	}
	d.cancelLibraryAdd()
	return true
}

func (m *libraryAddDialog) edit(key gocui.Key, ch rune) {
	switch {
	case key == gocui.KeyBackspace || key == gocui.KeyBackspace2:
		if m.name == "" {
			return
		}
		_, size := utf8.DecodeLastRuneInString(m.name)
		m.name = m.name[:len(m.name)-size]
	case key == gocui.KeySpace:
		m.name += " "
	case unicode.IsPrint(ch):
		m.name += string(ch)
	default:
		return
	}
	m.message = ""
}

func (m *libraryAddDialog) pathLine(width int) string {
	path := libraryDisplayText(displayOpenText(m.path))
	resetFileScroll(&m.pathScroll, m.path, path, width)
	if m.pathScroll != nil {
		path = path[m.pathScroll.offset:]
	}
	return runewidth.Truncate(path, max(0, width), "")
}

func (m *libraryAddDialog) drawForm(view *gocui.View) error {
	columns, _ := view.Size()
	nameLabel, pathLabel := "Name:      ", "Directory: "
	if columns < 16 {
		nameLabel, pathLabel = "N: ", "D: "
	}
	valueStart := 1 + len(nameLabel)
	valueWidth := columns - valueStart - 1
	name, nameWidth := libraryNameLine(m.name, valueWidth)
	inputBackground := libraryInputBackground(view.FgColor, view.BgColor)
	input := paneCells(name) + strings.Repeat(" ", valueWidth-nameWidth)
	path := paneCells(m.pathLine(valueWidth))
	message := paneCells(runewidth.Truncate(displayOpenText(m.message), columns-2, "…"))
	fmt.Fprintf(view, " \n %s\x1b[48;5;%dm%s\x1b[0m\n\n %s%s\n %s",
		nameLabel, inputBackground-1, input, pathLabel, path, message)
	return view.SetCursor(valueStart+nameWidth, 1)
}

func libraryInputBackground(foreground, background gocui.Attribute) gocui.Attribute {
	if foreground >= 1 && foreground <= 256 && background >= 1 && background <= 256 {
		fg := xtermPalette[foreground-1]
		bg := xtermPalette[background-1]
		var shade xtermRGB
		for channel := range shade {
			shade[channel] = (4*bg[channel] + fg[channel]) / 5
		}
		color := nearestXtermColor(shade)
		if xtermPalette[color] != bg {
			return gocui.Attribute(color + 1)
		}
	}
	const fallback = 239 + 1
	if background == fallback {
		return 237 + 1
	}
	return fallback
}

func libraryLabel(entry library.RegistryEntry) string {
	if entry.Name != "" {
		return displayOpenText(entry.Name)
	}
	return "DIR: " + displayOpenText(entry.Path)
}

func (r *reader) bindLibraryAdd(g *gocui.Gui) error {
	if err := g.SetKeybinding(libraryAddView, gocui.KeyEnter, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
		if !r.opener.saveLibraryAdd() {
			return nil
		}
		return r.closeLibraryAdd(g)
	}); err != nil {
		return err
	}
	return g.SetKeybinding(libraryAddView, gocui.KeyEsc, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
		r.opener.cancelLibraryAdd()
		return r.closeLibraryAdd(g)
	})
}

func (r *reader) closeLibraryAdd(g *gocui.Gui) error {
	g.Cursor = false
	if _, err := g.SetCurrentView(openView); err != nil {
		return err
	}
	return deleteDialogPane(g, libraryAddView)
}

func (r *reader) drawLibraryAdd(g *gocui.Gui, theme Theme) error {
	m := r.opener.libraryAdd
	if m == nil {
		return nil
	}
	w, h := g.Size()
	if w < bookDialogMinWidth || h < bookDialogMinHeight {
		return r.closeBookDialog(g)
	}
	width, height := min(w, libraryAddMaxWidth), 7
	footer := " Enter Save  Esc Cancel "
	if width-2 < len(footer) {
		footer = " ↵ Esc"
	}
	view, err := dialogPane(g, libraryAddView, "[Add Library]", footer,
		(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	view.Editable = true
	view.Editor = gocui.EditorFunc(func(_ *gocui.View, key gocui.Key, ch rune, _ gocui.Modifier) {
		m.edit(key, ch)
	})
	if err := m.drawForm(view); err != nil {
		return err
	}
	scheduleFileScroll(g, &m.pathScroll)
	_, err = g.SetCurrentView(libraryAddView)
	g.Cursor = err == nil
	return err
}

func libraryDisplayText(text string) string {
	var display strings.Builder
	for _, ch := range norm.NFC.String(text) {
		if runewidth.RuneWidth(ch) == 0 {
			// Termbox cannot combine a zero-width rune with the preceding cell.
			fmt.Fprintf(&display, "<%U>", ch)
		} else {
			display.WriteRune(ch)
		}
	}
	return display.String()
}

func libraryNameLine(name string, width int) (string, int) {
	line := libraryDisplayText(name)
	start, cells := len(line), 0
	for start > 0 {
		ch, size := utf8.DecodeLastRuneInString(line[:start])
		runeWidth := runewidth.RuneWidth(ch)
		if cells+runeWidth > width {
			break
		}
		start -= size
		cells += runeWidth
	}
	if start == len(line) && start != 0 && width > 0 {
		// A wide final rune needs a one-cell marker when the field is one cell wide.
		return ">", 1
	}
	return line[start:], cells
}
