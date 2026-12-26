package reader

import (
	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/tui/ui"
)

// ReaderPresenter owns the logical book and its position in the current layout.
type ReaderPresenter struct {
	RememberedLink              history.Bookmark
	linkTargets                 linkTargets
	links                       []linkRange
	active                      bool
	selection                   *TextSelection
	bookmarks                   []history.Bookmark
	bookmarkSource              []bookmarkRow
	Loaded                      bool
	SourceLines                 []SourceLine
	Images                      BookImages
	ImageRevision               uint64
	Width, Height               int
	ParagraphSpacing            int
	ParagraphIndent             int
	AuthorStyle, BookTitleStyle ui.TitleStyle
	ChapterStyle                ui.ChapterStyle
	ParagraphStyle              ui.ParagraphStyle
	Wrapped                     []Line
	Lines                       []Line
	PageTheme                   ui.Theme
	PageWidth                   int
	PageRows                    int
	PageStarts                  []int
	Visible                     int
	Spread                      bool
	TextLength                  int
	Position                    history.Position
	SavePosition                func(history.Position, float64) error
	CurrentPage                 int
	TotalPages                  int
}

// State describes the reading position and current pagination.
type State struct {
	Loaded                           bool
	Position                         history.Position
	CurrentPage, TotalPages, Visible int
}

// SetBook replaces the logical book and restores a saved position.
func (r *ReaderPresenter) SetBook(b *book.Book, position history.Position) {
	r.RememberedLink = history.Bookmark{}
	r.bookmarks, r.bookmarkSource = nil, nil
	r.selection = nil
	r.Position = position
	r.Loaded = true
	r.linkTargets = make(linkTargets)
	r.SourceLines = readingLines(b, r.linkTargets)
	r.links = nil
	r.Images = ReadImageSizes(b.Resources)
	r.ImageRevision++
	r.TextLength = 0
	for i := range r.SourceLines {
		row := &r.SourceLines[i]
		row.linkOffset = r.TextLength
		r.indexLinks(*row, r.TextLength)
		r.TextLength += row.Span()
	}
	r.TextLength = max(0, r.TextLength-1)
	r.PageWidth, r.CurrentPage, r.TotalPages = 0, 0, 0
}

func (r *ReaderPresenter) PageGeometry(columns, pages, index, height int, theme ui.Theme) (x, width, left, right, top, bottom int, showNumber bool) {
	width = min(72, columns-2)
	x = (columns - width) / 2
	if pages == 2 {
		x = index * columns / 2
		width = (index+1)*columns/2 - x
	}
	bottom = height - 1
	showNumber = theme.ShowPageNumbers && r.Loaded && height >= 4
	if showNumber {
		bottom--
	}
	padding := theme.PagePadding.Fit(width-2, bottom-1)
	return x, width, x + padding.Left, x + width - 1 - padding.Right, padding.Top, bottom - padding.Bottom, showNumber
}

// Reading returns the current reading state.
func (r *ReaderPresenter) Reading() State {
	return State{Loaded: r.Loaded, Position: r.Position, CurrentPage: r.CurrentPage, TotalPages: r.TotalPages, Visible: r.Visible}
}

// ReadingRows returns the ordinary text rows for a paginated page at the given width.
func (r *ReaderPresenter) ReadingRows(page, columns int) []string {
	if page < 1 || page > r.TotalPages || columns <= 0 {
		return nil
	}
	lines := r.Lines[r.PageStarts[page-1]:r.PageStarts[page]]
	rows := make([]string, len(lines))
	for index, line := range lines {
		rows[index] = r.ReadingRowText(line, columns)
	}
	return rows
}

func (r *ReaderPresenter) ReadingViewport(w, h int) (pages, pageHeight, progressBottom int) {
	progressBottom = h
	if h > 1 {
		progressBottom--
	}
	pageHeight = progressBottom - 1
	switch {
	case w < 5 || pageHeight < 3:
		pages = 0
	case r.Spread && w >= 12:
		pages = 2
	default:
		pages = 1
	}
	return
}

func (r *ReaderPresenter) SetReadingPage(page int, position history.Position) error {
	previous := r.CurrentPage
	if err := r.setReadingPage(page, position); err != nil {
		return err
	}
	if page != previous {
		r.selection = nil
	}
	return nil
}

func (r *ReaderPresenter) setReadingPage(page int, position history.Position) error {
	if r.SavePosition != nil {
		if err := r.SavePosition(position, ProgressPercent(r.ReadingFraction(page, position.Offset))); err != nil {
			return err
		}
	}
	r.showPage(page, position)
	return nil
}

func (r *ReaderPresenter) showPage(page int, position history.Position) {
	if r.CurrentPage != page {
		r.RememberedLink = history.Bookmark{}
	}
	r.Position, r.CurrentPage = position, page
	r.ImageRevision++
}

func (r *ReaderPresenter) Enter() { r.active = true }

func (r *ReaderPresenter) Suspend() { r.active = false }

func (r *ReaderPresenter) Resume() { r.active = true }

func (r *ReaderPresenter) Exit() {
	r.active = false
	r.selection = nil
}

// Reflow updates pagination for the latest viewport and active theme.
func (r *ReaderPresenter) Reflow(theme ui.Theme) {
	width, height := r.Width, r.Height
	pages, pageHeight, _ := r.ReadingViewport(width, height)
	if !r.Loaded || pages == 0 {
		// Keep the span of the current pagination while there is no room to reflow.
		if !r.Loaded {
			r.Visible = pages
		}
		r.SelectionInput(EndSelection, false, theme)
		return
	}
	_, _, left, right, top, bottom, _ := r.PageGeometry(width, pages, 0, pageHeight, theme)
	r.Paginate(right-left-1, bottom-top-1, pages, theme)
	r.CheckSelectionGeometry()
}

// TurnPage persists a page or spread turn and reports whether it moved.
func (r *ReaderPresenter) TurnPage(direction int) (bool, error) {
	next := max(1, r.CurrentPage+direction*r.Visible)
	if next > r.TotalPages || next == r.CurrentPage {
		return false, nil
	}
	if err := r.SetReadingPage(next, r.PagePosition(next)); err != nil {
		return false, err
	}
	return true, nil
}
