package tui

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"ader/internal/book"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

type textStyle struct {
	start, end int
	attributes gocui.Attribute
}

type textInsertion struct{ start, end, total int }

func (row sourceLine) logicalOffset(displayOffset int) int {
	i := sort.Search(len(row.insertions), func(i int) bool { return row.insertions[i].end > displayOffset })
	removed := 0
	if i > 0 {
		removed = row.insertions[i-1].total
	}
	if i < len(row.insertions) {
		removed += max(0, displayOffset-row.insertions[i].start)
	}
	return displayOffset - removed
}

func (row sourceLine) logicalText() string {
	if len(row.insertions) == 0 {
		return row.text
	}
	var text strings.Builder
	for start, ch := range row.text {
		if row.logicalOffset(start+utf8.RuneLen(ch)) == row.logicalOffset(start) {
			continue
		}
		if unicode.IsSpace(ch) {
			ch = ' '
		}
		text.WriteRune(ch)
	}
	return text.String()
}

type sourceText struct {
	text       strings.Builder
	styles     []textStyle
	markers    []textInsertion
	column     int
	space      bool
	spaceStyle gocui.Attribute
	quotation  bool
	preserve   bool
}

func (p *sourceText) write(run book.Inline) {
	p.quotation = p.quotation || run.Quotation
	var attrs gocui.Attribute
	if run.Strong {
		attrs |= gocui.AttrBold
	}
	if run.Emphasis {
		attrs |= gocui.AttrItalic
	}
	var marker string
	switch run.Kind {
	case book.Superscript:
		marker = "^{"
	case book.Subscript:
		marker = "_{"
	case book.ScriptEnd:
		marker = "}"
	}
	if marker != "" {
		p.flushSpace()
		start := p.text.Len()
		p.text.WriteString(marker)
		p.column += len(marker)
		p.markers = append(p.markers, textInsertion{start: start, end: p.text.Len()})
		p.styles = appendStyle(p.styles, start, p.text.Len(), attrs)
		return
	}
	for _, ch := range run.Text {
		if !p.preserve && unicode.IsSpace(ch) {
			if !p.space {
				p.spaceStyle = attrs
			}
			p.space = p.text.Len() != 0
			continue
		}
		p.flushSpace()
		start := p.text.Len()
		if p.preserve && ch == '\t' {
			cells := 8 - p.column%8
			p.text.WriteString(strings.Repeat(" ", cells))
			p.column += cells
		} else {
			p.text.WriteRune(ch)
			p.column += runewidth.RuneWidth(ch)
		}
		p.styles = appendStyle(p.styles, start, p.text.Len(), attrs)
	}
}

func (p *sourceText) flushSpace() {
	if p.space {
		start := p.text.Len()
		p.text.WriteByte(' ')
		p.styles = appendStyle(p.styles, start, p.text.Len(), p.spaceStyle)
		p.space = false
	}
}

// Saved positions use the reader's whitespace-normalized source lines.
// The displayed form can include additional spaces and script delimiters.
func (p *sourceText) logicalInsertions() []textInsertion {
	if !p.preserve && len(p.markers) == 0 {
		return nil
	}
	text := p.text.String()
	var insertions []textInsertion
	total := 0
	omit := func(start, end int) {
		if start < end {
			total += end - start
			insertions = append(insertions, textInsertion{start, end, total})
		}
	}
	// A gap can include both whitespace and delimiters. Keep one byte for
	// whitespace between words, matching strings.Fields joined by spaces.
	gap, space, marker := 0, -1, 0
	seenWord := false
	for i := 0; i < len(text); {
		if marker < len(p.markers) && i == p.markers[marker].start {
			i = p.markers[marker].end
			marker++
			continue
		}
		ch, size := utf8.DecodeRuneInString(text[i:])
		if unicode.IsSpace(ch) {
			if space < 0 {
				space = i
			}
		} else {
			if seenWord && space >= 0 {
				omit(gap, space)
				gap = space + 1
			}
			omit(gap, i)
			gap, space, seenWord = i+size, -1, true
		}
		i += size
	}
	omit(gap, len(text))
	return insertions
}

func appendStyle(styles []textStyle, start, end int, attrs gocui.Attribute) []textStyle {
	if attrs == 0 {
		return styles
	}
	if last := len(styles) - 1; last >= 0 && styles[last].end == start && styles[last].attributes == attrs {
		styles[last].end = end
		return styles
	}
	return append(styles, textStyle{start, end, attrs})
}

func sliceStyles(styles []textStyle, start, end, padding int) *[]textStyle {
	i := sort.Search(len(styles), func(i int) bool { return styles[i].end > start })
	var result []textStyle
	for ; i < len(styles) && styles[i].start < end; i++ {
		s := styles[i]
		result = append(result, textStyle{max(start, s.start) - start + padding, min(end, s.end) - start + padding, s.attributes})
	}
	if len(result) == 0 {
		return nil
	}
	return &result
}

// Alignment and chapter casing preserve the order of non-space runes.
// Rebase their spans after inserting or collapsing spaces and changing case.
func projectStyles(source, formatted string, styles []textStyle) []textStyle {
	if len(styles) == 0 || source == formatted {
		return styles
	}
	var result []textStyle
	pos, index := 0, 0
	for start, ch := range formatted {
		if pos == len(source) {
			break
		}
		if ch != ' ' {
			for pos < len(source) && source[pos] == ' ' {
				pos++
			}
			if pos == len(source) {
				break
			}
		} else if source[pos] != ' ' {
			continue
		}
		for index < len(styles) && styles[index].end <= pos {
			index++
		}
		if index < len(styles) && styles[index].start <= pos {
			result = appendStyle(result, start, start+utf8.RuneLen(ch), styles[index].attributes)
		}
		_, size := utf8.DecodeRuneInString(source[pos:])
		pos += size
	}
	return result
}

func styledLine(text string, row line, color, foreground gocui.Attribute, highlights []textStyle) string {
	return styledLineWithSelection(text, row, color, foreground, highlights, 0, 0)
}

func styledLineWithSelection(text string, row line, color, foreground gocui.Attribute, highlights []textStyle, start, end int) string {
	var styles []textStyle
	if row.styles != nil {
		styles = *row.styles
	}
	if len(highlights) != 0 {
		styles = mergeSpeechStyles(row.text, styles, highlights)
	}
	if len(styles) == 0 && start == end {
		return ansiText(text, color)
	}
	styles = projectStyles(row.text, text, styles)
	if len(highlights) != 0 {
		styles = fillSpeechWhitespace(text, styles, highlights[0].attributes)
	}
	if start != end {
		styles = mergeSpeechStyles(text, styles, []textStyle{{start, end, gocui.AttrReverse}})
	}
	var output strings.Builder
	at := 0
	for _, style := range styles {
		output.WriteString(ansiText(text[at:style.start], color))
		base := color
		if base == gocui.ColorDefault {
			base = foreground
		}
		output.WriteString(ansiText(text[style.start:style.end], base|style.attributes))
		at = style.end
	}
	output.WriteString(ansiText(text[at:], color))
	return output.String()
}

func fillSpeechWhitespace(text string, styles []textStyle, highlight gocui.Attribute) []textStyle {
	var gaps []textStyle
	end := -1
	for _, style := range styles {
		if style.attributes&highlight == 0 {
			continue
		}
		if end >= 0 && end < style.start && strings.TrimSpace(text[end:style.start]) == "" {
			gaps = append(gaps, textStyle{end, style.start, highlight})
		}
		end = style.end
	}
	if len(gaps) == 0 {
		return styles
	}
	return mergeSpeechStyles(text, styles, gaps)
}

func mergeSpeechStyles(text string, styles, highlights []textStyle) []textStyle {
	var merged []textStyle
	for i, ch := range text {
		for len(styles) != 0 && styles[0].end <= i {
			styles = styles[1:]
		}
		for len(highlights) != 0 && highlights[0].end <= i {
			highlights = highlights[1:]
		}
		var attrs gocui.Attribute
		if len(styles) != 0 && styles[0].start <= i {
			attrs = styles[0].attributes
		}
		if len(highlights) != 0 && highlights[0].start <= i {
			attrs |= highlights[0].attributes
		}
		merged = appendStyle(merged, i, i+utf8.RuneLen(ch), attrs)
	}
	return merged
}

func ansiText(text string, color gocui.Attribute) string {
	if text == "" || color == gocui.ColorDefault {
		return text
	}
	attrs := color & (gocui.AttrBold | gocui.AttrItalic | gocui.AttrUnderline | gocui.AttrReverse)
	var params string
	if base := color &^ attrs; base != gocui.ColorDefault {
		params = fmt.Sprintf("38;5;%d", base-1)
	}
	if attrs&gocui.AttrBold != 0 {
		params += ";1"
	}
	if attrs&gocui.AttrItalic != 0 {
		params += ";3"
	}
	if attrs&gocui.AttrUnderline != 0 {
		params += ";4"
	}
	if attrs&gocui.AttrReverse != 0 {
		params += ";7"
	}
	return "\x1b[" + strings.TrimPrefix(params, ";") + "m" + text + "\x1b[0m"
}
