package tui

import (
	"strings"
	"unicode"

	"github.com/mattn/go-runewidth"
)

// A part is a word, or a character cluster in a word that exceeds the line limit.
// Its source byte offset is independent of rendered case and line breaks.
type chapterPart struct {
	start, end  int
	left, right int
	offset      int
}

func chapterTitleEnd(source []sourceLine, start int) int {
	end := start + 1
	for end < len(source) && source[end].chapter && !source[end].chapterStart {
		end++
	}
	return end
}

func wrapChapter(source []sourceLine, width, offset int, style ChapterStyle) ([]line, int) {
	var raw strings.Builder
	for _, row := range source {
		raw.WriteString(row.text)
		raw.WriteByte(' ')
	}
	limit := max(1, width*3/4)
	text, parts := chapterParts(raw.String(), limit, style.Uppercase)
	if runewidth.StringWidth(text) <= limit {
		framed := style.Prefix + text + style.Suffix
		if text != "" && runewidth.StringWidth(framed) <= limit {
			text = framed
		}
		return []line{{text: text, offset: offset, chapter: true, chapterStart: true}}, raw.Len()
	}

	breaks := balancedChapterBreaks(parts, limit)
	var lines []line
	for start := 0; start < len(parts); {
		end := breaks[start]
		position := offset + parts[start].offset
		if start == 0 {
			position = offset
		}
		lines = append(lines, line{
			text: text[parts[start].start:parts[end-1].end], offset: position,
			chapter: true, chapterStart: start == 0,
		})
		start = end
	}
	return lines, raw.Len()
}

func chapterParts(source string, limit int, uppercase bool) (string, []chapterPart) {
	var text strings.Builder
	var parts []chapterPart
	column, offset := 0, 0
	for _, word := range strings.Fields(source) {
		offset += strings.Index(source[offset:], word)
		if text.Len() > 0 {
			text.WriteByte(' ')
			column++
		}
		shown := word
		if uppercase {
			shown = strings.ToUpper(word)
		}
		cells := runewidth.StringWidth(shown)
		if cells <= limit {
			start := text.Len()
			text.WriteString(shown)
			parts = append(parts, chapterPart{
				start: start, end: text.Len(), left: column, right: column + cells, offset: offset,
			})
			column += cells
		} else {
			// Only allow a break inside a word when the word alone exceeds the limit.
			first := len(parts)
			for i, ch := range word {
				if uppercase {
					ch = unicode.ToUpper(ch)
				}
				size := runewidth.RuneWidth(ch)
				start := text.Len()
				text.WriteRune(ch)
				if size == 0 && len(parts) > first {
					parts[len(parts)-1].end = text.Len()
					continue
				}
				parts = append(parts, chapterPart{
					start: start, end: text.Len(), left: column, right: column + size, offset: offset + i,
				})
				column += size
			}
		}
		offset += len(word)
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
