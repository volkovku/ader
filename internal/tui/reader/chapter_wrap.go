package reader

import (
	"ader/internal/tui/ui"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// A part is a word, or a character cluster in a word that exceeds the line limit.
// Its source byte offset is independent of rendered case and line breaks.
type chapterPart struct {
	start, end  int
	left, right int
	offset      int
}

func ChapterTitleEnd(source []SourceLine, start int) int {
	end := start + 1
	for end < len(source) && source[end].Chapter && !source[end].ChapterStart {
		end++
	}
	return end
}

func WrapChapter(source []SourceLine, width, offset int, style ui.ChapterStyle) ([]Line, int) {
	return bookLayout(source).wrapChapter(source, width, offset, style)
}

func (layout Line) wrapChapter(source []SourceLine, width, offset int, style ui.ChapterStyle) ([]Line, int) {
	var raw strings.Builder
	var rawStyles []TextStyle
	consumed := 0
	for _, row := range source {
		for _, s := range row.Styles {
			rawStyles = append(rawStyles, TextStyle{raw.Len() + s.Start, raw.Len() + s.End, s.Attributes})
		}
		raw.WriteString(row.Text)
		raw.WriteByte(' ')
		consumed += row.Span()
	}
	limit := max(1, width*3/4)
	text, parts := layout.chapterParts(raw.String(), limit, style.Uppercase)
	styles := ProjectStyles(raw.String(), text, rawStyles)
	speech := chapterSpeechRuns(source, raw.String(), text, parts, offset)
	if layout.displayWidth(text) <= limit {
		framed := style.Prefix + text + style.Suffix
		padding := 0
		if text != "" && layout.displayWidth(framed) <= limit {
			padding = len(style.Prefix)
		} else {
			framed = text
		}
		return []Line{{linked: layout.linked, Text: framed, Styles: SliceStyles(styles, 0, len(text), padding),
			Speech: CropSpeechRuns(speech, 0, len(text), padding), Offset: offset, Chapter: true, ChapterStart: true}}, consumed
	}

	breaks := balancedChapterBreaks(parts, limit)
	var lines []Line
	row, displayBase, logicalBase := 0, 0, 0
	for start := 0; start < len(parts); {
		end := breaks[start]
		for parts[start].offset >= displayBase+len(source[row].Text)+1 {
			displayBase += len(source[row].Text) + 1
			logicalBase += source[row].Span()
			row++
		}
		position := offset + logicalBase + source[row].LogicalOffset(parts[start].offset-displayBase)
		if start == 0 {
			position = offset
		}
		lines = append(lines, Line{
			linked: layout.linked, Text: text[parts[start].start:parts[end-1].end], Offset: position,
			Styles:  SliceStyles(styles, parts[start].start, parts[end-1].end, 0),
			Speech:  CropSpeechRuns(speech, parts[start].start, parts[end-1].end, 0),
			Chapter: true, ChapterStart: start == 0,
		})
		start = end
	}
	return lines, consumed
}

func chapterSpeechRuns(source []SourceLine, raw, rendered string, parts []chapterPart, base int) []SpeechRun {
	var runs []SpeechRun
	row, rawBase, previousEnd := 0, 0, 0
	for _, part := range parts {
		position, start := part.offset, part.start
		if start > previousEnd {
			start = previousEnd
			_, size := utf8.DecodeLastRuneInString(raw[:position])
			position -= size
		}
		previousEnd = part.end
		for i, ch := range rendered[start:part.end] {
			for position >= rawBase+len(source[row].Text)+1 {
				rawBase += len(source[row].Text) + 1
				base += source[row].Span()
				row++
			}
			_, size := utf8.DecodeRuneInString(raw[position:])
			relative := position - rawBase
			if source[row].Span() != 0 {
				display := start + i
				runs = appendSpeechRun(runs, display, display+utf8.RuneLen(ch),
					base+source[row].LogicalOffset(relative), base+source[row].LogicalOffset(relative+size))
			}
			position += size
		}
	}
	return runs
}

func (layout Line) chapterParts(source string, limit int, uppercase bool) (string, []chapterPart) {
	var text strings.Builder
	var parts []chapterPart
	column := 0
	appendWord := func(word string, offset int) {
		if text.Len() > 0 {
			text.WriteByte(' ')
			column++
		}
		shown := word
		if uppercase {
			shown = strings.ToUpper(word)
		}
		cells := layout.displayWidth(shown)
		if cells <= limit {
			start := text.Len()
			text.WriteString(shown)
			parts = append(parts, chapterPart{
				start: start, end: text.Len(), left: column, right: column + cells, offset: offset,
			})
			column += cells
		} else {
			// Only allow a break inside a word when the word alone exceeds the limit.
			state := -1
			for rest := word; rest != ""; {
				i := len(word) - len(rest)
				var cluster string
				cluster, rest, _, state = uniseg.FirstGraphemeClusterInString(rest, state)
				start := text.Len()
				if uppercase {
					for _, ch := range cluster {
						text.WriteRune(unicode.ToUpper(ch))
					}
				} else {
					text.WriteString(cluster)
				}
				size := layout.displayWidth(text.String()[start:])
				parts = append(parts, chapterPart{
					start: start, end: text.Len(), left: column, right: column + size, offset: offset + i,
				})
				column += size
			}
		}
	}
	start := 0
	clusters := uniseg.NewGraphemes(source)
	for clusters.Next() {
		if strings.TrimSpace(clusters.Str()) != "" {
			continue
		}
		left, right := clusters.Positions()
		if start < left {
			appendWord(source[start:left], start)
		}
		start = right
	}
	if start < len(source) {
		appendWord(source[start:], start)
	}
	return text.String(), parts
}

// Use the fewest lines and minimize their squared widths. For a word-wrapped
// title the total line width is fixed, so this minimizes variance.
func balancedChapterBreaks(parts []chapterPart, limit int) []int {
	type layout struct {
		rows int
		cost int64
	}
	best := make([]layout, len(parts)+1)
	breaks := make([]int, len(parts))
	for start := len(parts) - 1; start >= 0; start-- {
		for end := start + 1; end <= len(parts); end++ {
			width := parts[end-1].right - parts[start].left
			if width > limit && end > start+1 {
				break
			}
			rows := 1 + best[end].rows
			cells := int64(width)
			cost := cells*cells + best[end].cost
			if breaks[start] == 0 || rows < best[start].rows || (rows == best[start].rows && cost <= best[start].cost) {
				best[start] = layout{rows: rows, cost: cost}
				breaks[start] = end
			}
		}
	}
	return breaks
}
