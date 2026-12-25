package reader

import (
	"sort"
	"strings"
	"unicode"

	"ader/internal/history"
)

// SearchSource is a snapshot of the clipboard text and its source row index.
type SearchSource struct {
	Text string
	rows []bookmarkRow
}

// BuildSearchSource reads only the immutable source lines, independently of reflow.
func BuildSearchSource(lines []SourceLine) SearchSource {
	rows := indexSource(lines)
	var text strings.Builder
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		text.Grow(last.source + len(last.text))
	}
	for i, row := range rows {
		if i > 0 {
			text.WriteByte('\n')
		}
		text.WriteString(row.text)
	}
	return SearchSource{Text: text.String(), rows: rows}
}

// SourceOffset maps a reading position into the clipboard source. A wrapped
// preformatted row can start within whitespace omitted by the logical offset.
func (r *ReaderPresenter) SourceOffset(source SearchSource, position history.Position) int {
	r.bookmarkSource = source.rows
	point := copyPoint{offset: position.Offset}
	first := r.FirstLineAtOffset(position.Offset)
	if position.Row >= 0 && position.Row < len(r.Lines)-first {
		line := r.Lines[first+position.Row]
		if line.Offset == position.Offset && line.preformatted != nil {
			return r.bookmarkOffset(line.copyPoint(0), false)
		}
	}
	i := sort.Search(len(source.rows), func(i int) bool {
		return source.rows[i].logical > position.Offset
	}) - 1
	if i >= 0 {
		row := source.rows[i]
		line := r.SourceLines[row.index]
		if line.copiesRawText() {
			// Undo logical whitespace normalization before applying source
			// edits such as replacing an expanded tab with its original byte.
			offset := position.Offset - row.logical
			n := sort.Search(len(line.Insertions), func(i int) bool {
				insertion := line.Insertions[i]
				return insertion.end-insertion.total > offset
			})
			if n > 0 {
				offset += line.Insertions[n-1].total
			}
			point.origin = &preformattedCopy{start: offset}
		}
	}
	return r.bookmarkOffset(point, false)
}

// ResolveMatch projects a source range into the current pagination.
func (r *ReaderPresenter) ResolveMatch(source SearchSource, match history.Bookmark) history.Position {
	r.bookmarkSource = source.rows
	text := source.Text[match.Start:match.End]
	match.Start += len(text) - len(strings.TrimLeftFunc(text, unicode.IsSpace))
	return r.bookmarkPosition(match)
}

// Find the source interval covered by the page, excluding decorative rows.
func (r *ReaderPresenter) visibleMatches(page int, presentation Presentation) []history.Bookmark {
	if presentation.PreviewPage == 0 || presentation.Matches == nil {
		return nil
	}
	lines := r.Lines[r.PageStarts[page-1]:r.PageStarts[page]]
	start, end := -1, 0
	for _, line := range lines {
		if line.Speech == nil && line.preformatted == nil {
			continue
		}
		if start < 0 {
			start = r.bookmarkOffset(line.copyPoint(0), false)
		}
		end = r.bookmarkOffset(line.copyPoint(len(line.Text)), false)
	}
	if start < 0 {
		return nil
	}
	// A tab can span the last cell and still map to its first source byte.
	return presentation.Matches(start, end+1)
}
