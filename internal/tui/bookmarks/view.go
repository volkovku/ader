package bookmarks

import (
	"fmt"
	"strconv"
	"strings"

	"ader/internal/tui/navigation"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

type BookmarkView struct {
	navigation.View
	previewText               string
	previewWidth, previewRows int
	previewLines              []string
}

func (v BookmarkView) Rows(width, height, count int, padding ui.Padding) int {
	rows, _, _ := ui.PassageListLayout(min(width, 88), min(height, max(8, height*3/4)), count, padding)
	return rows
}

func (v *BookmarkView) Draw(g *gocui.Gui, theme ui.Theme, d *BookmarkPresenter, active bool) error {
	if d == nil {
		return nil
	}
	w, h := g.Size()
	width, height := min(w, 88), min(h, max(8, h*3/4))
	x, y := (w-width)/2, (h-height)/2
	rows, previewHeight, padding := ui.PassageListLayout(width, height, len(d.Entries), theme.ChapterListPadding)
	// Fit a copy while covered, keeping the editor attached to the live list.
	list := d.OpenList
	list.Fit(len(d.Entries), rows)
	viewport := ui.VerticalViewport{Rows: rows, Top: list.Top, Count: len(d.Entries)}
	bar := append(make([]string, padding.Top), viewport.Scrollbar()...)
	view, err := ui.InsetDialogPane(g, Pane, "[Bookmarks]", " Enter - Jump │ d / Delete - Ask to delete │ / Search │ Esc - Close ",
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor, 0, bar)
	if err != nil {
		return err
	}
	if active {
		d.OpenList = list
		if _, err := g.SetCurrentView(Pane); err != nil {
			return err
		}
	}
	view.Editable = true
	view.Editor = gocui.EditorFunc(func(_ *gocui.View, key gocui.Key, ch rune, _ gocui.Modifier) {
		if key == gocui.KeySpace {
			ch = ' '
		}
		d.Input(Edit, ch, rows)
	})
	prompt := d.Message
	if d.Searching {
		prompt = "/" + d.Query
	}
	ui.DrawPassageList(view, viewport, padding, list.Selected, "No bookmarks", prompt, func(i, width int) string {
		return listLine(d.Entries[i], width)
	})
	if previewHeight == 0 {
		return ui.DeleteDialogPane(g, Preview)
	}
	preview, err := ui.DialogPane(g, Preview, "[Preview]", "", x+1, y+height-1-previewHeight, width-2, previewHeight,
		theme.PageText, theme.PageBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	v.drawPreview(preview, d.Entries[list.Selected].Text, theme)
	return nil
}

func listLine(entry reader.BookmarkPassage, width int) string {
	number := strconv.Itoa(entry.Page)
	room := width - len(number)
	if room < 3 {
		return ui.TruncatePaneText(number, width, "")
	}
	label := ui.TruncatePaneText(entry.Label, room-3, "…")
	return label + " " + strings.Repeat(".", room-ui.PaneTextWidth(label)-2) + " " + number
}

func (v *BookmarkView) drawPreview(preview *gocui.View, text string, theme ui.Theme) {
	w, h := preview.Size()
	padding := theme.PagePadding.Fit(w, h)
	width, rows := w-padding.Left-padding.Right, h-padding.Top-padding.Bottom
	if v.previewText != text || v.previewWidth != width || v.previewRows != rows {
		v.previewText, v.previewWidth, v.previewRows = text, width, rows
		v.previewLines = nil
		for _, line := range strings.Split(text, "\n") {
			if len(v.previewLines) == rows {
				break
			}
			for _, wrapped := range reader.Wrap([]reader.SourceLine{{Text: line}}, width, 0, 0, ui.Theme{}) {
				v.previewLines = append(v.previewLines, ui.PaneCells(reader.ClipPageText(wrapped.Text, width)))
				if len(v.previewLines) == rows {
					break
				}
			}
		}
	}
	fmt.Fprint(preview, strings.Repeat(" \n", padding.Top))
	margin := strings.Repeat(" ", padding.Left)
	for _, line := range v.previewLines {
		fmt.Fprintln(preview, margin+line)
	}
}

func (v BookmarkView) Clear(g *gocui.Gui) error {
	if err := ui.DeleteDialogPane(g, Preview); err != nil {
		return err
	}
	return ui.DeleteDialogPane(g, Pane)
}

func (v BookmarkView) Bind(bind ui.Bind, input func(*gocui.Gui, Action) error) error {
	return ui.BindActions(bind, Pane, input, []ui.KeyAction[Action]{
		{Key: gocui.KeyEsc, Action: Close},
		{Key: gocui.KeyEnter, Action: Confirm},
		{Key: gocui.KeyArrowUp, Action: Previous},
		{Key: gocui.KeyArrowDown, Action: Next},
		{Key: gocui.KeyPgup, Action: PageUp},
		{Key: gocui.KeyPgdn, Action: PageDown},
		{Key: gocui.KeyBackspace, Action: Backspace},
		{Key: gocui.KeyBackspace2, Action: Backspace},
		{Key: gocui.KeyDelete, Action: Remove},
		{Key: 'd', Action: RemoveCharacter},
	})
}
