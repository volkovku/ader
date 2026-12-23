package translation

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"ader/internal/tui/reader"
	"ader/internal/tui/ui"

	"github.com/rivo/uniseg"
)

func translationRows(text string, width int, theme ui.Theme, source []reader.SourceLine, result bool) []string {
	lines := strings.Split(text, "\n")
	if !matchingLineBreaks(lines, source) {
		source = nil
	}
	var rows []string
	for i, line := range lines {
		line = ui.SanitizeText(strings.TrimSuffix(line, "\r"))
		if line == "" {
			rows = append(rows, " ")
			continue
		}
		layout := reader.SourceLine{Paragraph: result, IndentFirstLine: result}
		if source != nil {
			layout = source[i]
			if i > 0 && layout.SpaceBefore && !source[i-1].ChapterEnd {
				for n := 0; n < theme.ParagraphSpacing; n++ {
					rows = append(rows, " ")
				}
			}
		}
		rows = append(rows, wrapTranslationLine(line, width, layout, theme)...)
	}
	return rows
}

// A plain-text response can only be matched by position when its line breaks
// and blank lines agree with the source passage.
func matchingLineBreaks(lines []string, source []reader.SourceLine) bool {
	if len(lines) != len(source) {
		return false
	}
	for i, line := range lines {
		if (strings.TrimSpace(line) == "") != (strings.TrimSpace(source[i].Text) == "") {
			return false
		}
	}
	return true
}

type translationWord struct {
	start, end, width int
}

func translationWords(text string) []translationWord {
	var words []translationWord
	inWord := false
	clusters := uniseg.NewGraphemes(text)
	for clusters.Next() {
		start, end := clusters.Positions()
		ch, size := utf8.DecodeRuneInString(clusters.Str())
		if size == end-start && unicode.IsSpace(ch) && ch != '\u00a0' && ch != '\u202f' && ch != '\u2007' {
			inWord = false
			continue
		}
		if !inWord {
			words = append(words, translationWord{start: start})
			inWord = true
		}
		word := &words[len(words)-1]
		word.end = end
		word.width += ui.PaneTextWidth(clusters.Str())
	}
	return words
}

func wrapTranslationLine(text string, width int, source reader.SourceLine, theme ui.Theme) []string {
	words := translationWords(text)
	if len(words) == 0 {
		return []string{ui.PaneCells(reader.ClipPageText(text, width))}
	}
	alignment := ui.AlignLeft
	left, right, indent := max(0, source.Inset), 0, 0
	switch {
	case source.Chapter:
		left, alignment = 0, theme.Chapter.Alignment
	case source.TitleRole != reader.OrdinaryText:
		style := theme.BookTitle
		if source.TitleRole == reader.AuthorText {
			style = theme.Author
		}
		alignment = style.Alignment
		if alignment == ui.AlignLeft {
			left = style.EdgeIndent(width)
		} else {
			right = style.EdgeIndent(width)
		}
	case source.Preformatted:
		left, right = left+3, 3
	case left == 0:
		if source.IndentFirstLine {
			indent = max(0, theme.ParagraphIndent)
		}
		if source.Paragraph && !source.Subheading {
			alignment = theme.Paragraph.Alignment
		}
	}
	var rows []string
	for start := 0; start < len(words); {
		word := words[start]
		from, cells, padding := word.start, word.width, left
		if start == 0 {
			from, padding = 0, left+indent
			cells += ui.PaneTextWidth(text[:word.start])
			for cells > width && from < word.start {
				_, size := utf8.DecodeRuneInString(text[from:word.start])
				cells -= ui.PaneTextWidth(text[from : from+size])
				from += size
			}
		}
		room := max(0, width-cells)
		padding = min(padding, room)
		limit := width - min(right, room-padding)
		end := word.end
		next := start + 1
		for ; next < len(words); next++ {
			word := words[next]
			nextCells := cells + ui.PaneTextWidth(text[end:word.start]) + word.width
			if padding+nextCells > limit {
				break
			}
			cells, end = nextCells, word.end
		}
		if next == len(words) {
			end += len(reader.ClipPageText(text[end:], max(0, limit-padding-cells)))
		}
		prefix := strings.Repeat(" ", padding)
		if source.Bullet && start == 0 {
			if padding >= 3 {
				prefix = prefix[:padding-2] + "- "
			} else {
				markerColumn := min(max(1, left-2), width-2)
				rows = append(rows, strings.Repeat(" ", markerColumn)+"- ")
			}
		}
		line := reader.Line{Text: prefix + text[from:end], Paragraph: source.Paragraph,
			Continues: next < len(words), StartsSourceLine: start == 0}
		rows = append(rows, ui.PaneCells(line.Aligned(limit, alignment)))
		start = next
	}
	return rows
}
