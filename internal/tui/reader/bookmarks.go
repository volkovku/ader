package reader

import (
	"slices"
	"sort"
	"strings"

	"ader/internal/history"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/rivo/uniseg"
)

// The clipboard source preserves spaces that share a logical reading offset.
// Index each row once, omitting image-only rows and decorative separators.
type bookmarkRow struct {
	index, logical, source int
	text                   string
}

func (r *ReaderPresenter) indexBookmarkSource() {
	if r.bookmarkSource == nil {
		r.bookmarkSource = indexSource(r.SourceLines)
	}
}

func indexSource(lines []SourceLine) []bookmarkRow {
	var rows []bookmarkRow
	logical, source := 0, 0
	for i, row := range lines {
		span := row.Span()
		if span > 0 && !row.copyImageBlock {
			text := row.copySourceText()
			rows = append(rows, bookmarkRow{i, logical, source, text})
			source += len(text) + 1
		}
		logical += span
	}
	return rows
}

func (r *ReaderPresenter) bookmarkOffset(point copyPoint, snap bool) int {
	rows := r.bookmarkSource
	i := sort.Search(len(rows), func(i int) bool { return rows[i].logical > point.offset }) - 1
	if i < 0 {
		return 0
	}
	row := rows[i]
	line := r.SourceLines[row.index]
	if point.offset >= row.logical+line.Span() {
		if i == len(rows)-1 {
			return row.source + len(row.text)
		}
		return row.source + len(row.text) + 1
	}
	offset := point.inSourceRow(line, row.logical)
	if snap && (line.Chapter || len(line.Insertions) != 0 || len(line.copyEdits) != 0) {
		offset = copyGraphemeStart(row.text, offset)
	}
	return row.source + offset
}

// SetBookmarks installs the active source ranges for the current book.
func (r *ReaderPresenter) SetBookmarks(marks []history.Bookmark) {
	r.bookmarks = nil
	if len(marks) == 0 {
		return
	}
	r.indexBookmarkSource()
	for _, mark := range marks {
		if strings.TrimSpace(r.bookmarkText(mark)) != "" {
			r.bookmarks = append(r.bookmarks, mark)
		}
	}
}

func (r *ReaderPresenter) bookmarkText(mark history.Bookmark) string {
	rows := r.bookmarkSource
	var text strings.Builder
	i := sort.Search(len(rows), func(i int) bool { return rows[i].source > mark.Start }) - 1
	if i < 0 || mark.Start >= mark.End {
		return ""
	}
	for _, row := range rows[i:] {
		start, end := max(0, mark.Start-row.source), min(len(row.text), mark.End-row.source)
		if start > end {
			return ""
		}
		if copyGraphemeStart(row.text, start) != start || copyGraphemeStart(row.text, end) != end {
			return ""
		}
		text.WriteString(row.text[start:end])
		if mark.End <= row.source+len(row.text) {
			return text.String()
		}
		text.WriteByte('\n')
	}
	return ""
}

// SelectedBookmark returns the ordered source range of a bookmarkable selection.
func (r *ReaderPresenter) SelectedBookmark(theme ui.Theme) (history.Bookmark, bool) {
	if !r.Selecting() || r.selection.Anchor == r.selection.Caret {
		return history.Bookmark{}, false
	}
	r.indexBookmarkSource()
	first, last := r.selection.Bounds()
	mark := history.Bookmark{
		Start: r.bookmarkOffset(r.selectionCopyPoint(first, theme), true),
		End:   r.bookmarkOffset(r.selectionCopyPoint(last, theme), true),
	}
	return mark, strings.TrimSpace(r.bookmarkText(mark)) != ""
}

// AddBookmark highlights the saved range and starts a fresh selection at its end.
func (r *ReaderPresenter) AddBookmark(mark history.Bookmark, theme ui.Theme) {
	r.bookmarks = history.ReplaceBookmark(r.bookmarks, mark)
	if r.selection != nil {
		r.selection.shiftLocked = false
		r.selection.diagnostic = ""
		r.selectionInput(SelectionRight, false, theme, &mark)
	}
}

func (r *ReaderPresenter) bookmarkStyles(line Line, marks []history.Bookmark) []TextStyle {
	if len(marks) == 0 || (line.Speech == nil && line.preformatted == nil) {
		return nil
	}
	var styles []TextStyle
	clusters := uniseg.NewGraphemes(line.Text)
	for clusters.Next() {
		start, end := clusters.Positions()
		from := r.bookmarkOffset(line.copyPoint(start), false)
		to := r.bookmarkOffset(line.copyPoint(end), false)
		if from == to && clusters.Str() == " " && line.preformatted != nil && start >= line.preformatted.padding {
			// Interior cells of an expanded tab share the same source byte.
			rows := r.bookmarkSource
			row := rows[sort.Search(len(rows), func(i int) bool { return rows[i].source > from })-1]
			offset := from - row.source
			if offset < len(row.text) && row.text[offset] == '\t' {
				to++
			}
		}
		i := sort.Search(len(marks), func(i int) bool { return marks[i].End > from })
		if from < to && i < len(marks) && marks[i].Start < to {
			styles = AppendStyle(styles, start, end, gocui.AttrItalic)
		}
	}
	return styles
}

// BookmarkPassage is an active range with source text and its current location.
type BookmarkPassage struct {
	Range    history.Bookmark
	Text     string
	Label    string
	Position history.Position
	Page     int
}

// BookmarkPassages resolves the active ranges for the current pagination.
func (r *ReaderPresenter) BookmarkPassages() []BookmarkPassage {
	passages := make([]BookmarkPassage, 0, len(r.bookmarks))
	for _, mark := range r.bookmarks {
		position := r.bookmarkPosition(mark)
		text := r.bookmarkText(mark)
		passages = append(passages, BookmarkPassage{Range: mark, Text: text, Label: strings.Join(strings.Fields(text), " "), Position: position, Page: r.PageAtPosition(position)})
	}
	return passages
}

// Locate the first displayed source cluster, accounting for rows that share
// the same normalized offset and for omitted whitespace between wrapped rows.
func (r *ReaderPresenter) bookmarkPosition(mark history.Bookmark) history.Position {
	start := mark.Start
	rows := r.bookmarkSource
	row := rows[sort.Search(len(rows), func(i int) bool { return rows[i].source > start })-1]
	source := r.SourceLines[row.index]
	limit := source.Span() - 1
	if source.copiesRawText() {
		limit = len(source.Text)
	}
	offset := sort.Search(limit, func(i int) bool {
		point := copyPoint{offset: row.logical + i}
		if source.copiesRawText() {
			point = copyPoint{origin: &preformattedCopy{}, byteInLine: i}
		}
		return point.inSourceRow(source, row.logical) >= start-row.source
	})
	// Skip a hidden label or delimiter at the same source boundary.
	for _, edit := range source.copyEdits {
		if edit.start == offset && edit.text == "" {
			offset = edit.end
		}
	}
	if source.copiesRawText() {
		offset = source.LogicalOffset(offset)
	}
	logical := row.logical + offset
	first := r.FirstLineAtOffset(logical)
	if first > 0 && (first == len(r.Lines) || r.Lines[first].Offset != logical) {
		first--
	}
	for i := first; i < len(r.Lines); i++ {
		line := r.Lines[i]
		// A nonempty source interval at the row boundary can consist solely
		// of omitted whitespace and an inserted image label. Use the same
		// cluster projection as painting for this particular passage.
		styles := r.bookmarkStyles(line, []history.Bookmark{mark})
		if len(styles) == 0 {
			continue
		}
		logical = max(logical, line.copyPoint(styles[0].Start).offset)
		if line.Offset != logical {
			return history.Position{Offset: logical}
		}
		return r.LinePosition(i)
	}
	return history.Position{Offset: logical}
}

// DeleteBookmark removes a successfully deleted range from the reader.
func (r *ReaderPresenter) DeleteBookmark(mark history.Bookmark) {
	r.bookmarks = slices.DeleteFunc(r.bookmarks, func(old history.Bookmark) bool { return old == mark })
}

// A selection can extend beyond its last source character into an image
// label or other decoration. Locate the last selected, painted cluster and
// keep the original stop when a genuine space or newline was wrapped away.
func (r *ReaderPresenter) bookmarkEnd(mark history.Bookmark, last SelectionPoint, theme ui.Theme) SelectionPoint {
	first, _ := r.selection.Bounds()
	for i := last.Row; i >= first.Row; i-- {
		stop := 0
		if i == last.Row {
			stop = last.Stop
		}
		row, text, _ := r.selectionRowForStop(i, stop, theme)
		if len(row.Stops) == 0 {
			continue
		}
		if i != last.Row {
			row, text, _ = r.selectionRowForStop(i, len(row.Stops), theme)
			stop = len(row.Stops) - 1
		}
		line := r.Lines[i]
		styles := projectBookmarks(line.Text, text, r.bookmarkStyles(line, []history.Bookmark{mark}))
		if i == last.Row && stop == 0 && r.bookmarkOffset(line.copyPoint(len(line.Text)), false) > mark.End {
			// A normal wrap can put the same source boundary on either row.
			// Keep the stop the user chose if this row continues the source.
			return last
		}
		for j := len(styles) - 1; j >= 0; j-- {
			if styles[j].Start >= row.Stops[stop].Offset {
				continue
			}
			end := min(styles[j].End, row.Stops[stop].Offset)
			at := sort.Search(stop+1, func(k int) bool { return row.Stops[k].Offset >= end })
			point := SelectionPoint{Row: i, Stop: at}
			if r.bookmarkOffset(r.selectionCopyPoint(point, theme), false) == mark.End {
				return point
			}
			return last
		}
	}
	return last
}
