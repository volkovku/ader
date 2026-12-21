package tui

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/history"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const previewView = "chapter-preview"

const (
	chapterView            = "chapters"
	chapterDialogMinWidth  = 8
	chapterDialogMinHeight = 7
)

func (r *reader) openChapterDialog(g *gocui.Gui, _ *gocui.View) error {
	if g == nil || !r.loaded || r.chapterModal != nil {
		return nil
	}
	if r.opener.active || r.libraryScreen != nil || r.themePicker != nil || r.helpOpen || r.narration.modal() {
		return nil
	}
	w, h := g.Size()
	if w < chapterDialogMinWidth || h < chapterDialogMinHeight {
		return nil
	}
	d := r.initialChapterDialog()
	r.chapterModal = &d
	if err := r.drawChapterDialog(g, r.activeTheme()); err != nil {
		r.chapterModal = nil
		return err
	}
	_, err := g.SetCurrentView(chapterView)
	return err
}

func (r *reader) closeChapterDialog(g *gocui.Gui) error {
	if r.chapterModal == nil {
		return nil
	}
	r.chapterModal = nil
	if g == nil {
		r.helpOpen = false
		return nil
	}
	if r.helpOpen {
		r.helpOpen = false
		if err := deleteDialogPane(g, helpView); err != nil {
			return err
		}
	}
	if _, err := g.SetCurrentView("status"); err != nil && err != gocui.ErrUnknownView {
		return err
	}
	if err := deleteDialogPane(g, previewView); err != nil {
		return err
	}
	if err := deleteDialogPane(g, chapterView); err != nil {
		return err
	}
	return nil
}

func (r *reader) bindChapterDialog(g *gocui.Gui) error {
	for _, binding := range []struct {
		key     any
		handler func(*gocui.Gui, *gocui.View) error
	}{
		{gocui.KeyEsc, func(g *gocui.Gui, _ *gocui.View) error {
			if r.helpOpen {
				return r.closeHelp(g, nil)
			}
			return r.closeChapterDialog(g)
		}},
		{gocui.KeyEnter, func(g *gocui.Gui, _ *gocui.View) error {
			if r.helpOpen {
				return nil
			}
			return r.selectChapter(g)
		}},
		{gocui.KeyArrowUp, func(*gocui.Gui, *gocui.View) error {
			if !r.helpOpen {
				r.moveChapter(-1)
			}
			return nil
		}},
		{gocui.KeyArrowDown, func(*gocui.Gui, *gocui.View) error {
			if !r.helpOpen {
				r.moveChapter(1)
			}
			return nil
		}},
		{gocui.KeyBackspace, func(_ *gocui.Gui, v *gocui.View) error {
			r.editChapterSearch(v, gocui.KeyBackspace, 0, gocui.ModNone)
			return nil
		}},
		{gocui.KeyBackspace2, func(_ *gocui.Gui, v *gocui.View) error {
			r.editChapterSearch(v, gocui.KeyBackspace2, 0, gocui.ModNone)
			return nil
		}},
	} {
		if err := g.SetKeybinding(chapterView, binding.key, gocui.ModNone, binding.handler); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) drawChapterDialog(g *gocui.Gui, theme Theme) error {
	if r.chapterModal == nil || g == nil {
		return nil
	}
	w, h := g.Size()
	width, height := min(w, 88), min(h, max(8, h*3/4))
	x, y := (w-width)/2, (h-height)/2
	footer := " Enter - Select │ / Search │ Esc - Close "
	view, err := dialogPane(g, chapterView, "[Chapters]", footer,
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	view.Editable = true
	view.Editor = gocui.EditorFunc(r.editChapterSearch)
	if _, err := g.SetCurrentView(chapterView); err != nil {
		return err
	}
	interiorRows := height - 2
	previewHeight := min(10, interiorRows-2)
	if len(r.chapters) == 0 || previewHeight < 4 {
		r.drawChapterList(view, interiorRows, theme.ChapterListPadding)
		return deleteDialogPane(g, previewView)
	}
	r.drawChapterList(view, interiorRows-previewHeight, theme.ChapterListPadding)
	preview, err := dialogPane(g, previewView, "[Preview]", "",
		x+1, y+height-1-previewHeight, width-2, previewHeight,
		theme.PageText, theme.PageBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	r.drawChapterPreview(preview, theme)
	return nil
}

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
		offset += row.span()
	}
	return entries
}

func tocChapters(source []sourceLine, toc []book.TOCEntry) []chapterEntry {
	if len(toc) == 0 {
		return chapterEntries(source)
	}
	targets := make(map[string]chapterEntry)
	offset := 0
	for i, row := range source {
		for _, id := range row.targets {
			if _, found := targets[id]; !found {
				targets[id] = chapterEntry{source: i, offset: offset}
			}
		}
		offset += row.span()
	}
	var chapters []chapterEntry
	var visit func([]book.TOCEntry)
	visit = func(entries []book.TOCEntry) {
		for _, entry := range entries {
			if target, found := targets[entry.TargetID]; found && entry.Title != "" {
				target.title = entry.Title
				chapters = append(chapters, target)
			}
			visit(entry.Children)
		}
	}
	visit(toc)
	if len(chapters) == 0 {
		return chapterEntries(source)
	}
	sort.SliceStable(chapters, func(i, j int) bool { return chapters[i].offset < chapters[j].offset })
	return chapters
}

func (r *reader) chapterPage(entry chapterEntry) int {
	return r.pageAtPosition(r.chapterPosition(entry))
}

func (r *reader) chapterPosition(entry chapterEntry) history.Position {
	if r.sourceLines[entry.source].chapterStart {
		for i := r.firstLineAtOffset(entry.offset); i < len(r.lines) && r.lines[i].offset == entry.offset; i++ {
			if r.lines[i].chapterStart {
				return r.linePosition(i)
			}
		}
	}
	return history.Position{Offset: entry.offset}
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

func (r *reader) initialChapterDialog() chapterDialog {
	next := sort.Search(len(r.chapters), func(i int) bool { return r.chapterPage(r.chapters[i]) >= r.currentPage })
	if next == len(r.chapters) || r.chapterPage(r.chapters[next]) != r.currentPage {
		next = max(0, next-1)
	}
	return chapterDialog{selected: next}
}

func (r *reader) selectChapter(g *gocui.Gui) error {
	d := r.chapterModal
	if d == nil {
		return nil
	}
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
	if len(r.chapters) == 0 {
		return nil
	}
	entry := r.chapters[d.selected]
	position := r.chapterPosition(entry)
	if err := r.goToPage(r.pageAtPosition(position), position); err != nil {
		return err
	}
	return r.closeChapterDialog(g)
}

func (r *reader) moveChapter(step int) {
	d := r.chapterModal
	if d != nil && !d.searching && len(r.chapters) > 0 {
		d.selected = min(max(0, d.selected+step), len(r.chapters)-1)
		d.message = ""
	}
}

func (r *reader) editChapterSearch(_ *gocui.View, key gocui.Key, ch rune, _ gocui.Modifier) {
	if r.helpOpen {
		return
	}
	d := r.chapterModal
	if d == nil {
		return
	}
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

func (r *reader) drawChapterPreview(preview *gocui.View, theme Theme) {
	d := r.chapterModal
	if d == nil || len(r.chapters) == 0 {
		return
	}
	pw, ph := preview.Size()
	// Leave one blank row before the heading, even when it wraps.
	theme.PagePadding.Top = 1
	theme.Chapter.SpaceAbove = 0
	padding := theme.PagePadding.fit(pw, ph)
	textWidth := pw - padding.Left - padding.Right
	textRows := ph - padding.Top - padding.Bottom
	start := r.chapters[d.selected].source
	titleEnd := start
	if r.sourceLines[start].chapter {
		titleEnd = chapterTitleEnd(r.sourceLines, start)
	}
	end := min(len(r.sourceLines), titleEnd+textRows+1)
	for _, next := range r.chapters[d.selected+1:] {
		if next.source > start && next.source >= titleEnd {
			end = min(end, next.source)
			break
		}
	}
	sample := reader{sourceLines: r.sourceLines[start:end]}
	sample.paginate(textWidth, textRows, 1, theme)
	fmt.Fprint(preview, strings.Repeat(" \n", padding.Top))
	text := sample.pageText(1, textWidth)
	margin := strings.Repeat(" ", padding.Left)
	fmt.Fprint(preview, margin+strings.ReplaceAll(text, "\n", "\n"+margin))
}

func dialogPane(g *gocui.Gui, name, title, footer string, x, y, w, h int, fg, bg, focus gocui.Attribute) (*gocui.View, error) {
	frameName := name + "-frame"
	frame, err := g.SetView(frameName, x-1, y-1, x+w, y+h)
	if err != nil && err != gocui.ErrUnknownView {
		return nil, err
	}
	frame.Frame = false
	frame.FgColor, frame.BgColor = focus, bg
	frame.Clear()
	label := runewidth.Truncate(title, w-2, "")
	top := "╭" + paneCells(label) + strings.Repeat("─", w-2-runewidth.StringWidth(label)) + "╮\n"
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

func (r *reader) drawChapterList(v *gocui.View, h int, padding Padding) {
	d := r.chapterModal
	if d == nil {
		return
	}
	w, _ := v.Size()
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
	display := prompt
	if runewidth.StringWidth(display) > promptWidth {
		display = runewidth.Truncate(display, promptWidth, "")
	}
	footer := runewidth.FillRight(strings.Repeat(" ", footerLeft)+display, footerWidth) + indicators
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

// paneTextWidth measures text with the same cell layout as paneCells.
func paneTextWidth(text string) int {
	width := 0
	for _, ch := range text {
		width++
		if ch >= 0x80 && runewidth.RuneWidth(ch) == 2 {
			width++
		}
	}
	return width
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
