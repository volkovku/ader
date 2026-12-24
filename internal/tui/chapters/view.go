package chapters

import (
	"fmt"
	"strconv"
	"strings"

	"ader/internal/tui/navigation"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const PreviewView = "chapter-preview"

const (
	ChapterPane            = "chapters"
	ChapterDialogMinWidth  = 8
	ChapterDialogMinHeight = 7
)

type ChapterView struct {
	navigation.View
}

func (v ChapterView) Rows(terminalWidth, terminalHeight, count int, padding ui.Padding) int {
	height := min(terminalHeight, max(8, terminalHeight*3/4))
	rows, _, _ := listLayout(min(terminalWidth, 88), height, count, padding)
	return rows
}

func listLayout(width, height, count int, padding ui.Padding) (rows, previewHeight int, fitted ui.Padding) {
	interior := height - 2
	previewHeight = min(10, interior-2)
	if count == 0 || previewHeight < 4 {
		previewHeight = 0
	}
	available := interior - previewHeight - 1 // Reserve the search prompt.
	if width == ChapterDialogMinWidth && height == ChapterDialogMinHeight {
		// Leave space between the single list row and the search prompt.
		padding.Bottom++
	}
	fitted = padding.Fit(width-2, available)
	return available - fitted.Top - fitted.Bottom, previewHeight, fitted
}

func (v ChapterView) Draw(g *gocui.Gui, theme ui.Theme, r *reader.ReaderPresenter, d *ChapterPresenter, entries []Entry, edit gocui.EditorFunc) error {
	if d == nil || g == nil {
		return nil
	}
	w, h := g.Size()
	width, height := min(w, 88), min(h, max(8, h*3/4))
	x, y := (w-width)/2, (h-height)/2
	footer := " Enter - Select │ / Search │ Esc - Close "
	rows, previewHeight, padding := listLayout(width, height, len(entries), theme.ChapterListPadding)
	d.Fit(len(entries), rows)
	viewport := ui.VerticalViewport{Rows: rows, Top: d.Top, Count: len(entries)}
	bar := append(make([]string, padding.Top), viewport.Scrollbar()...)
	view, err := ui.InsetDialogPane(g, ChapterPane, "[Chapters]", footer,
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor, 0, bar)
	if err != nil {
		return err
	}
	view.Editable = true
	view.Editor = edit
	if _, err := g.SetCurrentView(ChapterPane); err != nil {
		return err
	}
	drawChapterList(d, r, entries, view, viewport, padding)
	if previewHeight == 0 {
		return ui.DeleteDialogPane(g, PreviewView)
	}
	preview, err := ui.DialogPane(g, PreviewView, "[Preview]", "",
		x+1, y+height-1-previewHeight, width-2, previewHeight,
		theme.PageText, theme.PageBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	drawChapterPreview(d, r, entries, preview, theme)
	return nil
}

func drawChapterPreview(d *ChapterPresenter, r *reader.ReaderPresenter, entries []Entry, preview *gocui.View, theme ui.Theme) {
	if d == nil || len(entries) == 0 {
		return
	}
	pw, ph := preview.Size()
	// Leave one blank row before the heading, even when it wraps.
	theme.PagePadding.Top = 1
	theme.Chapter.SpaceAbove = 0
	padding := theme.PagePadding.Fit(pw, ph)
	textWidth := pw - padding.Left - padding.Right
	textRows := ph - padding.Top - padding.Bottom
	start := entries[d.Selected].Source
	titleEnd := start
	if r.SourceLines[start].Chapter {
		titleEnd = reader.ChapterTitleEnd(r.SourceLines, start)
	}
	end := min(len(r.SourceLines), titleEnd+textRows+1)
	for _, next := range entries[d.Selected+1:] {
		if next.Source > start && next.Source >= titleEnd {
			end = min(end, next.Source)
			break
		}
	}
	sample := reader.ReaderPresenter{SourceLines: r.SourceLines[start:end]}
	sample.Paginate(textWidth, textRows, 1, theme)
	fmt.Fprint(preview, strings.Repeat(" \n", padding.Top))
	text := (&reader.ReaderView{}).PageText(&sample, 1, textWidth, reader.Presentation{})
	margin := strings.Repeat(" ", padding.Left)
	fmt.Fprint(preview, margin+strings.ReplaceAll(text, "\n", "\n"+margin))
}

func drawChapterList(d *ChapterPresenter, r *reader.ReaderPresenter, entries []Entry, v *gocui.View, viewport ui.VerticalViewport, padding ui.Padding) {
	if d == nil {
		return
	}
	w, _ := v.Size()
	width := w - padding.Left - padding.Right
	margin := strings.Repeat(" ", padding.Left)
	for row := 0; row < padding.Top; row++ {
		fmt.Fprintln(v, " ")
	}
	rows := viewport.Rows
	end := min(len(entries), d.Top+rows)
	for row := 0; row < rows; row++ {
		i := d.Top + row
		label := " "
		switch {
		case i < end:
			label = ChapterListLine(entries[i].Title, Page(r, entries[i]), width)
			if i == d.Selected {
				label = fmt.Sprintf("\x1b[38;5;%d;7m%s\x1b[0m", v.FgColor-1, label)
			}
		case len(entries) == 0 && row == 0:
			label = runewidth.Truncate("No chapters", width, "")
		}
		fmt.Fprintln(v, margin+ui.PaneCells(label))
	}
	fmt.Fprint(v, strings.Repeat(" \n", padding.Bottom))

	prompt := d.Message
	if d.Searching {
		prompt = "/" + d.Query
	}
	arrows := viewport.Indicators()
	footerWidth := w - ui.PaneTextWidth(arrows)
	margin = margin[:min(padding.Left, footerWidth)]
	promptWidth := min(width, footerWidth-len(margin))
	display := ui.TruncatePaneText(prompt, promptWidth, "")
	footer := margin + display
	fmt.Fprint(v, ui.PaneCells(footer)+strings.Repeat(" ", footerWidth-ui.PaneTextWidth(footer))+arrows)
}

func ChapterListLine(title string, page, width int) string {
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

func (v ChapterView) Bind(bind ui.Bind, input func(*gocui.Gui, ChapterAction) error) error {
	return ui.BindActions(bind, ChapterPane, input, []ui.KeyAction[ChapterAction]{
		{Key: gocui.KeyEsc, Action: DismissChapters},
		{Key: gocui.KeyEnter, Action: SelectChapter},
		{Key: gocui.KeyArrowUp, Action: PreviousChapter},
		{Key: gocui.KeyArrowDown, Action: NextChapter},
		{Key: gocui.KeyPgup, Action: PreviousChapterPage},
		{Key: gocui.KeyPgdn, Action: NextChapterPage},
		{Key: gocui.KeyBackspace, Action: DeleteChapterQueryCharacter},
		{Key: gocui.KeyBackspace2, Action: DeleteChapterQueryCharacter},
	})
}
