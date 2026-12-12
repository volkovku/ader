package tui

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const (
	chaptersView = "chapters"
	previewView  = "chapter-preview"
)

type chapterEntry struct {
	title          string
	source, offset int
}

func chapterEntries(source []sourceLine) []chapterEntry {
	var entries []chapterEntry
	offset := 0
	for i, row := range source {
		if row.chapterStart {
			var title []string
			for _, heading := range source[i:] {
				if heading.text != "" {
					title = append(title, heading.text)
				}
				if heading.chapterEnd {
					break
				}
			}
			label := strings.Join(title, " ")
			if label == "" {
				label = "Untitled chapter"
			}
			entries = append(entries, chapterEntry{title: label, source: i, offset: offset})
		}
		offset += len(row.text) + 1
	}
	return entries
}

func (r *reader) chapterPage(entry chapterEntry) int {
	index := sort.Search(len(r.lines), func(i int) bool { return r.lines[i].offset >= entry.offset })
	return sort.Search(len(r.pageStarts), func(i int) bool { return r.pageStarts[i] > index })
}

type chapterDialog struct {
	selected, top  int
	searching      bool
	query, message string
	pattern        *regexp.Regexp
}

func (d *chapterDialog) find(entries []chapterEntry, direction int) {
	if d.pattern == nil {
		return
	}
	for step := 1; step <= len(entries); step++ {
		i := (d.selected + direction*step + len(entries)) % len(entries)
		if d.pattern.MatchString(entries[i].title) {
			d.selected = i
			d.message = ""
			return
		}
	}
	d.message = "Pattern not found"
}

func (r *reader) readerKey(ch rune, handler func(*gocui.Gui, *gocui.View) error) func(*gocui.Gui, *gocui.View) error {
	return func(g *gocui.Gui, v *gocui.View) error {
		if d := r.chapterDialog; d != nil {
			if d.searching {
				d.query += string(ch)
			}
			return nil
		}
		return handler(g, v)
	}
}

func (r *reader) bindChapters(g *gocui.Gui) error {
	if err := g.SetKeybinding("", 'c', gocui.ModNone, r.readerKey('c', r.openChapters)); err != nil {
		return err
	}
	for _, key := range []gocui.Key{gocui.KeyArrowUp, gocui.KeyArrowDown, gocui.KeyEnter, gocui.KeyEsc} {
		key := key
		if err := g.SetKeybinding(chaptersView, key, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			d := r.chapterDialog
			if d == nil {
				return nil
			}
			switch key {
			case gocui.KeyEsc:
				return r.closeChapters(g)
			case gocui.KeyEnter:
				if d.searching {
					d.searching = false
					if d.query != "" || d.pattern == nil {
						pattern, err := regexp.Compile("(?i)" + d.query)
						if err != nil {
							d.message = "Invalid search pattern"
							return nil
						}
						d.pattern = pattern
					}
					d.find(r.chapters, 1)
					return nil
				}
				if len(r.chapters) > 0 {
					r.currentPage = r.chapterPage(r.chapters[d.selected])
					return r.closeChapters(g)
				}
			case gocui.KeyArrowUp, gocui.KeyArrowDown:
				if !d.searching && len(r.chapters) > 0 {
					delta := 1
					if key == gocui.KeyArrowUp {
						delta = -1
					}
					d.selected = min(max(0, d.selected+delta), len(r.chapters)-1)
					d.message = ""
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) openChapters(_ *gocui.Gui, _ *gocui.View) error {
	if r.totalPages == 0 {
		return nil
	}
	next := sort.Search(len(r.chapters), func(i int) bool { return r.chapterPage(r.chapters[i]) >= r.currentPage })
	if next == len(r.chapters) || r.chapterPage(r.chapters[next]) != r.currentPage {
		next = max(0, next-1)
	}
	r.chapterDialog = &chapterDialog{selected: next}
	return nil
}

func (r *reader) closeChapters(g *gocui.Gui) error {
	if r.chapterDialog == nil {
		return nil
	}
	r.chapterDialog = nil
	if _, err := g.SetCurrentView("status"); err != nil {
		return err
	}
	for _, name := range []string{chaptersView, chaptersView + "-frame", previewView, previewView + "-frame"} {
		if err := g.DeleteView(name); err != nil && err != gocui.ErrUnknownView {
			return err
		}
	}
	return nil
}

func (r *reader) editChapterSearch(_ *gocui.View, key gocui.Key, ch rune, _ gocui.Modifier) {
	d := r.chapterDialog
	if d.searching {
		switch {
		case key == gocui.KeyBackspace || key == gocui.KeyBackspace2:
			_, size := utf8.DecodeLastRuneInString(d.query)
			d.query = d.query[:len(d.query)-size]
		case key == gocui.KeySpace:
			d.query += " "
		case unicode.IsPrint(ch):
			d.query += string(ch)
		}
		return
	}
	switch ch {
	case '/':
		d.searching, d.query, d.message = true, "", ""
	case 'n':
		d.find(r.chapters, 1)
	case 'N':
		d.find(r.chapters, -1)
	}
}

func (r *reader) drawChapters(g *gocui.Gui, theme Theme, pageWidth, pageHeight int) error {
	d := r.chapterDialog
	if d == nil {
		return nil
	}
	const minListHeight = 4  // Two frame rows, one entry and a footer.
	const previewHeight = 10 // Includes the two frame rows.
	if pageWidth < 5 || pageHeight < minListHeight+previewHeight {
		return r.closeChapters(g)
	}
	w, h := g.Size()
	style := theme.Chapters
	width := max(min(pageWidth, 14), pageWidth*min(max(style.WidthPercent, 1), 100)/100)
	height := max(minListHeight+previewHeight, pageHeight*min(max(style.HeightPercent, 1), 100)/100)
	x, y := (w-width)/2, (h-height)/2
	listHeight := height - previewHeight

	list, err := chapterPane(g, chaptersView, "[Chapters]", "", x, y, width, listHeight, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	preview, err := chapterPane(g, previewView, "[Preview]", " Enter - Select │ Esc - Close ", x, y+listHeight, width, previewHeight, theme.PageText, theme.PageBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	list.Editable = true
	list.Editor = gocui.EditorFunc(r.editChapterSearch)
	if _, err := g.SetCurrentView(chaptersView); err != nil {
		return err
	}
	r.drawChapterList(list, style.Padding)
	if len(r.chapters) == 0 {
		return nil
	}
	pw, ph := preview.Size()
	// Leave one blank row before the heading, even when it wraps.
	theme.PagePadding.Top = 1
	theme.Chapter.SpaceAbove = 0
	padding := theme.PagePadding.fit(pw, ph)
	textWidth := pw - padding.Left - padding.Right
	textRows := ph - padding.Top - padding.Bottom
	start := r.chapters[d.selected].source
	end := min(len(r.sourceLines), start+textRows+1)
	if d.selected+1 < len(r.chapters) {
		end = min(end, r.chapters[d.selected+1].source)
	}
	sample := reader{sourceLines: r.sourceLines[start:end]}
	sample.paginate(textWidth, textRows, 1, theme)
	fmt.Fprint(preview, strings.Repeat(" \n", padding.Top))
	text := sample.pageText(1, textWidth)
	margin := strings.Repeat(" ", padding.Left)
	fmt.Fprint(preview, margin+strings.ReplaceAll(paneCells(text), "\n", "\n"+margin))
	return nil
}

func chapterPane(g *gocui.Gui, name, title, footer string, x, y, w, h int, fg, bg, focus gocui.Attribute) (*gocui.View, error) {
	frameName := name + "-frame"
	frame, err := g.SetView(frameName, x-1, y-1, x+w, y+h)
	if err != nil && err != gocui.ErrUnknownView {
		return nil, err
	}
	frame.Frame = false
	frame.FgColor, frame.BgColor = focus, bg
	frame.Clear()
	label := runewidth.Truncate(title, w-2, "")
	top := "╭" + label + strings.Repeat("─", w-2-runewidth.StringWidth(label)) + "╮\n"
	middle := "│" + strings.Repeat(" ", w-2) + "│\n"
	footer = runewidth.Truncate(footer, w-2, "")
	remaining := w - 2 - runewidth.StringWidth(footer)
	bottom := "╰" + footer + strings.Repeat("─", remaining) + "╯"
	fmt.Fprint(frame, top+strings.Repeat(middle, h-2)+bottom)
	if _, err := g.SetViewOnTop(frameName); err != nil {
		return nil, err
	}
	v, err := g.SetView(name, x, y, x+w-1, y+h-1)
	if err != nil && err != gocui.ErrUnknownView {
		return nil, err
	}
	v.Frame = false
	v.FgColor, v.BgColor = fg, bg
	v.Clear()
	return g.SetViewOnTop(name)
}

func (r *reader) drawChapterList(v *gocui.View, padding Padding) {
	d := r.chapterDialog
	w, h := v.Size()
	padding = padding.fit(w, h-1)
	width := w - padding.Left - padding.Right
	rows := h - 1 - padding.Top - padding.Bottom
	margin := strings.Repeat(" ", padding.Left)
	for row := 0; row < padding.Top; row++ {
		fmt.Fprintln(v, " ")
	}
	d.top = max(0, min(d.top, d.selected, len(r.chapters)-rows))
	d.top = max(d.top, d.selected-rows+1)
	end := min(len(r.chapters), d.top+rows)
	for row := 0; row < rows; row++ {
		i := d.top + row
		label := " "
		switch {
		case i < end:
			label = chapterListLine(r.chapters[i].title, r.chapterPage(r.chapters[i]), width)
			if i == d.selected {
				label = fmt.Sprintf("\x1b[38;5;%d;7m%s\x1b[0m", v.FgColor-1, label)
			}
		case len(r.chapters) == 0 && row == 0:
			label = runewidth.Truncate("No chapters", width, "")
		}
		fmt.Fprintln(v, margin+paneCells(label))
	}
	fmt.Fprint(v, strings.Repeat(" \n", padding.Bottom))

	prompt := d.message
	if d.searching {
		prompt = "/" + d.query
	}
	indicators := ""
	if d.top > 0 {
		indicators += "↑"
	}
	if end < len(r.chapters) {
		indicators += "↓"
	}
	footerWidth := w - runewidth.StringWidth(indicators)
	footerLeft := min(padding.Left, footerWidth)
	promptWidth := min(width, footerWidth-footerLeft)
	prompt = runewidth.Truncate(prompt, promptWidth, "")
	footer := runewidth.FillRight(strings.Repeat(" ", footerLeft)+prompt, footerWidth) + indicators
	fmt.Fprint(v, paneCells(footer))
}

func chapterListLine(title string, page, width int) string {
	number := strconv.Itoa(page)
	room := width - len(number)
	if room < 3 {
		return runewidth.Truncate(number, width, "")
	}
	if room == 3 {
		title = ""
	} else {
		title = runewidth.Truncate(title, room-3, "…")
	}
	return title + " " + strings.Repeat(".", room-runewidth.StringWidth(title)-2) + " " + number
}

// gocui advances one cell per rune. Leave the extra cell that termbox skips
// when it paints a wide character so the following text stays visible.
func paneCells(text string) string {
	var cells strings.Builder
	for _, ch := range text {
		cells.WriteRune(ch)
		if runewidth.RuneWidth(ch) == 2 {
			cells.WriteByte(' ')
		}
	}
	return cells.String()
}
