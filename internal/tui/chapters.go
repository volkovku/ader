package tui

import (
	"ader/internal/history"
	"ader/internal/tui/chapters"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

type chapterEntry = chapters.Entry
type chapterDialog = chapters.ChapterPresenter
type ChapterAction = chapters.ChapterAction
type ChapterState = chapters.ChapterState

const PreviewView = chapters.PreviewView
const ChapterPane = chapters.ChapterPane
const ChapterDialogMinWidth = chapters.ChapterDialogMinWidth
const ChapterDialogMinHeight = chapters.ChapterDialogMinHeight
const ShowChapters = chapters.ShowChapters
const DismissChapters = chapters.DismissChapters
const PreviousChapter = chapters.PreviousChapter
const NextChapter = chapters.NextChapter
const PreviousChapterPage = chapters.PreviousChapterPage
const NextChapterPage = chapters.NextChapterPage
const SelectChapter = chapters.SelectChapter
const EditChapterQuery = chapters.EditChapterQuery
const DeleteChapterQueryCharacter = chapters.DeleteChapterQueryCharacter

var ChapterEntries = chapters.ChapterEntries
var TocChapters = chapters.TocChapters
var ChapterListLine = chapters.ChapterListLine

func (r *AppPresenter) beginChapters() {
	d := r.initialChapterDialog()
	r.chapterModal = &d
	r.pushRoute(ChapterPane, r.chapterModal)
}

func (r *terminalView) closeChapterDialog(g *gocui.Gui) error {
	if r.chapterModal == nil {
		return nil
	}
	hadHelp := r.HelpOpen
	r.dismissChapters()
	return r.clearChapters(g, hadHelp)
}

func (r *terminalView) clearChapters(g *gocui.Gui, helpWasOpen bool) error {
	if g == nil {
		return nil
	}
	if helpWasOpen {
		if err := DeleteDialogPane(g, HelpPane); err != nil {
			return err
		}
	}
	if _, err := g.SetCurrentView("status"); err != nil && err != gocui.ErrUnknownView {
		return err
	}
	if err := DeleteDialogPane(g, PreviewView); err != nil {
		return err
	}
	if err := DeleteDialogPane(g, ChapterPane); err != nil {
		return err
	}
	return nil
}

func (r *terminalView) selectChapter(g *gocui.Gui) error {
	if err := r.Chapter(SelectChapter, 0); err != nil {
		// The presenter keeps the selection open and exposes the diagnostic.
		return nil
	}
	if r.chapterModal == nil {
		return r.clearChapters(g, false)
	}
	return nil
}

func (r *terminalView) editChapterSearch(_ *gocui.View, key gocui.Key, ch rune, _ gocui.Modifier) {
	switch key {
	case gocui.KeyBackspace, gocui.KeyBackspace2:
		_ = r.Chapter(DeleteChapterQueryCharacter, 0)
	case gocui.KeySpace:
		_ = r.Chapter(EditChapterQuery, ' ')
	default:
		_ = r.Chapter(EditChapterQuery, ch)
	}
}

func (r *terminalView) bindChapterDialog(g *gocui.Gui) error {
	return (chapters.ChapterView{}).Bind(r.routeBinder(g, ChapterPane), func(g *gocui.Gui, action ChapterAction) error {
		switch action {
		case DismissChapters:
			if r.HelpOpen {
				return r.closeHelp(g, nil)
			}
			return r.closeChapterDialog(g)
		case SelectChapter:
			return r.selectChapter(g)
		case PreviousChapterPage, NextChapterPage:
			width, height := g.Size()
			r.pageChapters(action, width, height)
			return nil
		default:
			return r.Chapter(action, 0)
		}
	})
}

func (r *AppPresenter) chapterRows(width, height int) int {
	return (chapters.ChapterView{}).Rows(width, height, len(r.chapters), r.activeTheme().ChapterListPadding)
}

func (r *AppPresenter) pageChapters(action ChapterAction, width, height int) {
	direction := 1
	if action == PreviousChapterPage {
		direction = -1
	}
	r.chapterModal.MovePage(r.chapters, r.chapterRows(width, height), direction)
}

func (r *terminalView) drawChapterDialog(g *gocui.Gui, theme Theme) error {
	return (chapters.ChapterView{}).Draw(g, theme, &r.Reader, r.chapterModal, r.chapters, r.editChapterSearch)
}

func (r *AppPresenter) confirmChapter() error {
	d := r.chapterModal
	if d == nil || d.ConfirmSearch(r.chapters) || len(r.chapters) == 0 {
		return nil
	}
	position := r.chapterPosition(r.chapters[d.Selected])
	if err := r.goToPage(r.PageAtPosition(position), position); err != nil {
		d.Message = "Save position: " + ui.SanitizeText(err.Error())
		return err
	}
	r.dismissChapters()
	return nil
}

func (r *AppPresenter) initialChapterDialog() chapterDialog {
	return chapters.Initial(r.chapters, r.CurrentPage, r.chapterPage)
}

func (r *AppPresenter) chapterPage(entry chapterEntry) int {
	return chapters.Page(&r.Reader, entry)
}

func (r *AppPresenter) chapterPosition(entry chapterEntry) history.Position {
	return chapters.Position(&r.Reader, entry)
}
