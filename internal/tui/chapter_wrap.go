package tui

import (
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

func chapterTitleEnd(source []sourceLine, start int) int {
	end := start + 1
	for end < len(source) && source[end].chapter && !source[end].chapterStart {
		end++
	}
	return end
}

func wrapChapter(source []sourceLine, width, offset int, style ChapterStyle) ([]line, int) {
	var raw strings.Builder
	var rawStyles []textStyle
	consumed := 0
	for _, row := range source {
		for _, s := range row.styles {
			rawStyles = append(rawStyles, textStyle{raw.Len() + s.start, raw.Len() + s.end, s.attributes})
		}
		raw.WriteString(row.text)
		raw.WriteByte(' ')
		consumed += row.span()
	}
	limit := max(1, width*3/4)
	text, parts := chapterParts(raw.String(), limit, style.Uppercase)
	styles := projectStyles(raw.String(), text, rawStyles)
	speech := chapterSpeechRuns(source, raw.String(), text, parts, offset)
	if paneTextWidth(text) <= limit {
		framed := style.Prefix + text + style.Suffix
		padding := 0
		if text != "" && paneTextWidth(framed) <= limit {
			padding = len(style.Prefix)
		} else {
			framed = text
		}
		return []line{{text: framed, styles: sliceStyles(styles, 0, len(text), padding),
			speech: cropSpeechRuns(speech, 0, len(text), padding), offset: offset, chapter: true, chapterStart: true}}, consumed
	}

	breaks := balancedChapterBreaks(parts, limit)
	var lines []line
	row, displayBase, logicalBase := 0, 0, 0
	for start := 0; start < len(parts); {
		end := breaks[start]
		for parts[start].offset >= displayBase+len(source[row].text)+1 {
			displayBase += len(source[row].text) + 1
			logicalBase += source[row].span()
			row++
		}
		position := offset + logicalBase + source[row].logicalOffset(parts[start].offset-displayBase)
		if start == 0 {
			position = offset
		}
		lines = append(lines, line{
			text: text[parts[start].start:parts[end-1].end], offset: position,
			styles:  sliceStyles(styles, parts[start].start, parts[end-1].end, 0),
			speech:  cropSpeechRuns(speech, parts[start].start, parts[end-1].end, 0),
			chapter: true, chapterStart: start == 0,
		})
		start = end
	}
	return lines, consumed
}

func chapterSpeechRuns(source []sourceLine, raw, rendered string, parts []chapterPart, base int) []speechRun {
	var runs []speechRun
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
			for position >= rawBase+len(source[row].text)+1 {
				rawBase += len(source[row].text) + 1
				base += source[row].span()
				row++
			}
			_, size := utf8.DecodeRuneInString(raw[position:])
			relative := position - rawBase
			if source[row].span() != 0 {
				display := start + i
				runs = appendSpeechRun(runs, display, display+utf8.RuneLen(ch),
					base+source[row].logicalOffset(relative), base+source[row].logicalOffset(relative+size))
			}
			position += size
		}
	}
	return runs
}

func chapterParts(source string, limit int, uppercase bool) (string, []chapterPart) {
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
		cells := paneTextWidth(shown)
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
				size := paneTextWidth(text.String()[start:])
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
