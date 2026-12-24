package reader

import (
	"strings"

	"ader/internal/tui/ui"

	"github.com/rivo/uniseg"
)

// CopySelection writes the half-open selection in book order and reports whether
// selection ended. Rendering adds no text to the payload, and a real source
// space or newline alone is copyable.
func (r *ReaderPresenter) CopySelection(write func(string) error, theme ui.Theme) bool {
	text := r.SelectionText(theme)
	if text == "" {
		return false
	}
	if err := write(text); err != nil {
		r.SetSelectionDiagnostic("Clipboard unavailable · c Retry · Esc Cancel")
		return false
	}
	r.SelectionInput(EndSelection, false, theme)
	return true
}

// SelectionDiagnostic describes a retryable selection error, if any.
func (r *ReaderPresenter) SelectionDiagnostic() string {
	if r.selection != nil {
		return r.selection.diagnostic
	}
	return ""
}

// SetSelectionDiagnostic sets the message shown while the selection is active.
func (r *ReaderPresenter) SetSelectionDiagnostic(message string) {
	if r.selection != nil {
		r.selection.diagnostic = message
	}
}

type copyPoint struct {
	offset     int // Logical offset, or a location within the source row for preformatted text.
	origin     *preformattedCopy
	byteInLine int
}

// SelectedPassage contains the source text and layout of the selected lines.
type SelectedPassage struct {
	Text  string
	Lines []SourceLine
}

// SelectionPassage captures the selection and its source layout for translation.
func (r *ReaderPresenter) SelectionPassage(theme ui.Theme) SelectedPassage {
	var passage SelectedPassage
	passage.Text = r.selectionText(theme, func(row SourceLine, text string) {
		for _, line := range strings.Split(text, "\n") {
			passage.Lines = append(passage.Lines, SourceLine{
				Text: line, Chapter: row.Chapter, ChapterEnd: row.ChapterEnd,
				Subheading: row.Subheading, Preformatted: row.Preformatted,
				Inset: row.Inset, Bullet: row.Bullet, TitleRole: row.TitleRole,
				SpaceBefore: row.SpaceBefore, IndentFirstLine: row.IndentFirstLine, Paragraph: row.Paragraph,
			})
			row.SpaceBefore, row.IndentFirstLine, row.Bullet = false, false, false
		}
	})
	return passage
}

// SelectionText returns the half-open selection as source text in book order.
func (r *ReaderPresenter) SelectionText(theme ui.Theme) string {
	return r.selectionText(theme, nil)
}

func (r *ReaderPresenter) selectionText(theme ui.Theme, capture func(SourceLine, string)) string {
	s := r.selection
	if s == nil || s.Caret == s.Anchor {
		return ""
	}
	first, last := s.Bounds()
	from, to := r.selectionCopyPoint(first, theme), r.selectionCopyPoint(last, theme)
	if from == to {
		return ""
	}

	var out strings.Builder
	base := 0
	for _, row := range r.SourceLines {
		span := row.Span()
		edge := base + span
		if span == 0 || from.offset >= edge {
			base = edge
			continue
		}
		if row.copyImageBlock {
			if to.offset < edge {
				break
			}
			base = edge
			continue
		}
		text := row.copySourceText()
		snap := row.Chapter || len(row.Insertions) != 0 || len(row.copyEdits) != 0
		start := 0
		if from.offset >= base {
			start = from.inSourceRow(row, base)
			if snap {
				start = copyGraphemeStart(text, start)
			}
		}
		if to.offset < edge {
			end := to.inSourceRow(row, base)
			if snap {
				end = copyGraphemeStart(text, end)
			}
			if capture != nil {
				capture(row, text[start:end])
			}
			out.WriteString(text[start:end])
			break
		}
		if capture != nil {
			capture(row, text[start:])
		}
		out.WriteString(text[start:])
		out.WriteByte('\n')
		base = edge
	}
	return out.String()
}

func (r *ReaderPresenter) selectionCopyPoint(p SelectionPoint, theme ui.Theme) copyPoint {
	row, rendered, _ := r.selectionRowForStop(p.Row, p.Stop, theme)
	line := &r.Lines[p.Row]
	offset := unalignedCopyOffset(line.Text, rendered, row.Stops[p.Stop].Offset)
	return line.copyPoint(offset)
}

func (line Line) copyPoint(offset int) copyPoint {
	if line.preformatted != nil {
		return copyPoint{offset: line.Offset, origin: line.preformatted, byteInLine: offset}
	}

	// Speech runs already project chapter casing, frames and inserted markup
	// onto the logical source. A caret in synthetic text maps to its edge.
	source := line.Offset
	if line.Speech != nil {
		for _, run := range *line.Speech {
			switch {
			case offset <= run.Display.Start:
				return copyPoint{offset: run.Source.Start}
			case offset < run.Display.End:
				if run.Display.End-run.Display.Start == run.Source.End-run.Source.Start {
					return copyPoint{offset: run.Source.Start + offset - run.Display.Start}
				}
				return copyPoint{offset: run.Source.Start}
			case offset == run.Display.End:
				return copyPoint{offset: run.Source.End}
			}
			source = run.Source.End
		}
	}
	return copyPoint{offset: source}
}

func leadingSpaces(text string) int {
	return len(text) - len(strings.TrimLeft(text, " "))
}

// Alignment prepends padding or inserts ASCII spaces into a row. Match
// those bytes back to the wrapped row in the same order as the caret stops.
func unalignedCopyOffset(raw, rendered string, offset int) int {
	if raw == rendered {
		return offset
	}
	padding := leadingSpaces(rendered) - leadingSpaces(raw)
	// A leading combining mark can join the last alignment space.
	if offset <= padding {
		return 0
	}
	visible := rendered[padding:offset]
	if strings.HasPrefix(raw, visible) {
		return len(visible)
	}
	from := 0
	for i := 0; i < len(visible); i++ {
		if from < len(raw) && visible[i] == raw[from] {
			from++
		}
	}
	return from
}

func (p copyPoint) inSourceRow(row SourceLine, base int) int {
	offset := p.offset - base
	if p.origin != nil {
		offset = p.origin.start + max(0, p.byteInLine-p.origin.padding)
	}
	delta := 0
	for _, edit := range row.copyEdits {
		if offset < edit.start || offset == edit.start && !edit.beforeCaret {
			break
		}
		if offset < edit.end {
			return edit.start + delta
		}
		delta += len(edit.text) - (edit.end - edit.start)
	}
	return offset + delta
}

func (row SourceLine) copySourceText() string {
	source := row.Text
	if !row.copiesRawText() {
		source = row.LogicalText()
	}
	if len(row.copyEdits) == 0 {
		return source
	}
	var text strings.Builder
	start := 0
	for _, edit := range row.copyEdits {
		text.WriteString(source[start:edit.start])
		text.WriteString(edit.text)
		start = edit.end
	}
	text.WriteString(source[start:])
	return text.String()
}

func copyGraphemeStart(text string, offset int) int {
	if offset == 0 || offset == len(text) {
		return offset
	}
	// Chapter casing or removing inline markup can change cluster boundaries.
	clusters := uniseg.NewGraphemes(text)
	for clusters.Next() {
		start, end := clusters.Positions()
		if offset < end {
			return start
		}
	}
	return offset
}
