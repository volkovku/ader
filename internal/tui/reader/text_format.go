package reader

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"
)

type TextStyle struct {
	Start, End int
	Attributes gocui.Attribute
}

type TextInsertion struct{ start, end, total int }

// A copy edit replaces bytes kept in the rendered or position text with
// their source equivalent. Empty replacements omit synthetic text.
type copyEdit struct {
	start, end  int
	text        string
	beforeCaret bool // Leading source whitespace trimmed from the rendered row.
}

func (row SourceLine) normalizedCopyEdits(edits []copyEdit) []copyEdit {
	out := edits[:0]
	for _, edit := range edits {
		edit.start, edit.end = row.LogicalOffset(edit.start), row.LogicalOffset(edit.end)
		if edit.start < edit.end || edit.text != "" {
			out = append(out, edit)
		}
	}
	return out
}

func (row SourceLine) LogicalOffset(displayOffset int) int {
	i := sort.Search(len(row.Insertions), func(i int) bool { return row.Insertions[i].end > displayOffset })
	removed := 0
	if i > 0 {
		removed = row.Insertions[i-1].total
	}
	if i < len(row.Insertions) {
		removed += max(0, displayOffset-row.Insertions[i].start)
	}
	return displayOffset - removed
}

func (row SourceLine) LogicalText() string {
	if len(row.Insertions) == 0 {
		return row.Text
	}
	var text strings.Builder
	for start, ch := range row.Text {
		if row.LogicalOffset(start+utf8.RuneLen(ch)) == row.LogicalOffset(start) {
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
	links              []sourceLink
	lastLink           string
	text               strings.Builder
	sourceSpaces       strings.Builder
	styles             []TextStyle
	markers            []TextInsertion
	copyEdits          []copyEdit
	column             int
	space              bool
	sourceSpacePending bool
	spaceStyle         gocui.Attribute
	quotation          bool
	preserve           bool
}

func collapsibleCopySpace(ch rune) bool {
	return ch <= unicode.MaxASCII && unicode.IsSpace(ch)
}

func (p *sourceText) writeImageLabel(run book.Inline) {
	p.flushSpace()
	start, edits := p.text.Len(), len(p.copyEdits)
	run.Text = "[" + run.Text + "]"
	p.write(run)
	p.copyEdits = append(p.copyEdits[:edits], copyEdit{start: start, end: p.text.Len()})
}

func (p *sourceText) write(run book.Inline) {
	start := p.text.Len()
	if strings.HasPrefix(run.Link, "#") {
		defer p.recordLink(run.Link, start)
	} else if run.Kind != book.Text || run.Text != "" {
		// An inline ID marker has no text of its own. It can sit inside
		// a linked label without separating its adjacent styled runs.
		p.lastLink = ""
	}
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
		p.markers = append(p.markers, TextInsertion{start: start, end: p.text.Len()})
		if p.preserve {
			p.copyEdits = append(p.copyEdits, copyEdit{start: start, end: p.text.Len()})
		}
		p.styles = AppendStyle(p.styles, start, p.text.Len(), attrs)
		return
	}
	for _, ch := range run.Text {
		if !p.preserve && unicode.IsSpace(ch) {
			if !p.space {
				p.spaceStyle = attrs
			}
			p.space = p.text.Len() != 0
			if ch <= unicode.MaxASCII {
				p.sourceSpacePending = true
			} else {
				// Collapse each ordinary run, but keep it on its original
				// side of the literal space. Leading ordinary runs trim.
				if p.sourceSpacePending && (p.space || p.sourceSpaces.Len() != 0) {
					p.sourceSpaces.WriteByte(' ')
				}
				p.sourceSpaces.WriteRune(ch)
				p.sourceSpacePending = false
			}
			continue
		}
		p.flushSpace()
		start := p.text.Len()
		if p.preserve && ch == '\t' {
			cells := 8 - p.column%8
			p.text.WriteString(strings.Repeat(" ", cells))
			p.copyEdits = append(p.copyEdits, copyEdit{start: start, end: p.text.Len(), text: "\t"})
			p.column += cells
		} else {
			p.text.WriteRune(ch)
			p.column += runewidth.RuneWidth(ch)
		}
		p.styles = AppendStyle(p.styles, start, p.text.Len(), attrs)
	}
}

func (p *sourceText) flushSpace() {
	if p.sourceSpacePending && p.sourceSpaces.Len() != 0 {
		p.sourceSpaces.WriteByte(' ')
	}
	p.sourceSpacePending = false
	start := p.text.Len()
	if p.space {
		p.text.WriteByte(' ')
		p.recordCopySpaces(start, start+1, false)
		p.styles = AppendStyle(p.styles, start, p.text.Len(), p.spaceStyle)
		p.space = false
	} else {
		p.recordCopySpaces(start, start, true)
	}
}

func (p *sourceText) recordCopySpaces(start, end int, beforeCaret bool) {
	if p.sourceSpaces.Len() != 0 {
		p.copyEdits = append(p.copyEdits, copyEdit{start: start, end: end, text: p.sourceSpaces.String(), beforeCaret: beforeCaret})
		p.sourceSpaces.Reset()
	}
}

// Saved positions use the reader's whitespace-normalized source lines.
// The displayed form can include additional spaces and script delimiters.
func (p *sourceText) logicalInsertions() []TextInsertion {
	if !p.preserve && len(p.markers) == 0 {
		return nil
	}
	text := p.text.String()
	var insertions []TextInsertion
	total := 0
	omit := func(start, end int) {
		if start < end {
			total += end - start
			insertions = append(insertions, TextInsertion{start, end, total})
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

func AppendStyle(styles []TextStyle, start, end int, attrs gocui.Attribute) []TextStyle {
	if attrs == 0 {
		return styles
	}
	if last := len(styles) - 1; last >= 0 && styles[last].End == start && styles[last].Attributes == attrs {
		styles[last].End = end
		return styles
	}
	return append(styles, TextStyle{start, end, attrs})
}

func SliceStyles(styles []TextStyle, start, end, padding int) *[]TextStyle {
	i := sort.Search(len(styles), func(i int) bool { return styles[i].End > start })
	var result []TextStyle
	for ; i < len(styles) && styles[i].Start < end; i++ {
		s := styles[i]
		result = append(result, TextStyle{max(start, s.Start) - start + padding, min(end, s.End) - start + padding, s.Attributes})
	}
	if len(result) == 0 {
		return nil
	}
	return &result
}

// ui.Alignment and chapter casing preserve the order of non-space runes.
// Rebase their spans after inserting or collapsing spaces and changing case.
func ProjectStyles(source, formatted string, styles []TextStyle) []TextStyle {
	if len(styles) == 0 || source == formatted {
		return styles
	}
	var result []TextStyle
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
		for index < len(styles) && styles[index].End <= pos {
			index++
		}
		if index < len(styles) && styles[index].Start <= pos {
			result = AppendStyle(result, start, start+utf8.RuneLen(ch), styles[index].Attributes)
		}
		_, size := utf8.DecodeRuneInString(source[pos:])
		pos += size
	}
	return result
}

func StyledLine(text string, row Line, color, foreground gocui.Attribute, highlights []TextStyle) string {
	return StyledLineWithSelection(text, row, color, foreground, highlights, 0, 0)
}

func StyledLineWithSelection(text string, row Line, color, foreground gocui.Attribute, highlights []TextStyle, start, end int) string {
	return styledLine(text, row, color, foreground, highlights, start, end, lineMarks{})
}

type lineMarks struct {
	match, secondary, bookmarks, links []TextStyle
	muted, focus, linkForeground       gocui.Attribute
}

func styledLine(text string, row Line, color, foreground gocui.Attribute, highlights []TextStyle, start, end int, marks lineMarks) string {
	var styles []TextStyle
	if row.Styles != nil {
		styles = *row.Styles
	}
	if len(highlights) != 0 {
		styles = MergeSpeechStyles(row.Text, styles, highlights)
	}
	if len(styles) == 0 && start == end && len(marks.bookmarks)+len(marks.match)+len(marks.secondary)+len(marks.links) == 0 {
		return ui.AnsiText(row.displayText(text), color)
	}
	styles = ProjectStyles(row.Text, text, styles)
	if len(highlights) != 0 {
		styles = fillSpeechWhitespace(text, styles, highlights[0].Attributes)
	}
	if start != end {
		styles = MergeSpeechStyles(text, styles, []TextStyle{{start, end, gocui.AttrReverse}})
	}
	if len(marks.match) != 0 {
		match := projectRanges(row.Text, text, marks.match)
		for i := range match {
			match[i].Attributes = gocui.AttrReverse
		}
		styles = MergeSpeechStyles(text, styles, match)
	}
	if len(marks.links) != 0 {
		styles = MergeSpeechStyles(text, styles, projectRanges(row.Text, text, marks.links))
	}
	styles = row.graphemeStyles(text, styles)
	bookmarks := row.graphemeStyles(text, projectRanges(row.Text, text, marks.bookmarks))
	secondary := row.graphemeStyles(text, projectRanges(row.Text, text, marks.secondary))
	var output strings.Builder
	at := 0
	paint := func(from, end int, attrs gocui.Attribute) {
		for len(secondary) > 0 && secondary[0].Start < end {
			hit := secondary[0]
			if from < hit.Start {
				output.WriteString(ui.AnsiText(row.displayText(text[from:hit.Start]), attrs))
				from = hit.Start
			}
			to := min(hit.End, end)
			hitStyle := attrs
			if marks.linkForeground != 0 {
				hitStyle = attrs&^(gocui.AttrBold-1) | marks.linkForeground
			}
			if attrs&gocui.AttrReverse != 0 {
				output.WriteString(ui.AnsiText(row.displayText(text[from:to]), hitStyle))
			} else {
				fmt.Fprintf(&output, "\x1b[48;5;%dm%s\x1b[0m", marks.muted-1, ui.AnsiText(row.displayText(text[from:to]), hitStyle))
			}
			from = to
			if to == hit.End {
				secondary = secondary[1:]
			} else {
				secondary[0].Start = to
			}
		}
		output.WriteString(ui.AnsiText(row.displayText(text[from:end]), attrs))
	}
	write := func(end int, base, attrs gocui.Attribute) {
		for len(bookmarks) > 0 && bookmarks[0].Start < end {
			mark := bookmarks[0]
			paint(at, mark.Start, base|attrs)
			at = min(mark.End, end)
			format := base & (gocui.AttrBold | gocui.AttrItalic | gocui.AttrUnderline | gocui.AttrReverse)
			paint(mark.Start, at, marks.focus|gocui.AttrItalic|attrs|format)
			if at == mark.End {
				bookmarks = bookmarks[1:]
			} else {
				bookmarks[0].Start = at
			}
		}
		paint(at, end, base|attrs)
		at = end
	}
	for _, style := range styles {
		write(style.Start, color, 0)
		base := color
		// An inline foreground replaces the row color. Keep the formatting
		// bits independent so bookmarks can still supply their own color.
		const colorMask = gocui.AttrBold - 1
		if fg := style.Attributes & colorMask; fg != 0 {
			base = base&^colorMask | fg
			style.Attributes &^= colorMask
		} else if base == gocui.ColorDefault {
			base = foreground
		}
		write(style.End, base, style.Attributes)
	}
	write(len(text), color, 0)
	return output.String()
}

func fillSpeechWhitespace(text string, styles []TextStyle, highlight gocui.Attribute) []TextStyle {
	var gaps []TextStyle
	end := -1
	for _, style := range styles {
		if style.Attributes&highlight == 0 {
			continue
		}
		if end >= 0 && end < style.Start && strings.TrimSpace(text[end:style.Start]) == "" {
			gaps = append(gaps, TextStyle{end, style.Start, highlight})
		}
		end = style.End
	}
	if len(gaps) == 0 {
		return styles
	}
	return MergeSpeechStyles(text, styles, gaps)
}

func MergeSpeechStyles(text string, styles, highlights []TextStyle) []TextStyle {
	var merged []TextStyle
	for i, ch := range text {
		for len(styles) != 0 && styles[0].End <= i {
			styles = styles[1:]
		}
		for len(highlights) != 0 && highlights[0].End <= i {
			highlights = highlights[1:]
		}
		var attrs gocui.Attribute
		if len(styles) != 0 && styles[0].Start <= i {
			attrs = styles[0].Attributes
		}
		if len(highlights) != 0 && highlights[0].Start <= i {
			attrs |= highlights[0].Attributes
		}
		merged = AppendStyle(merged, i, i+utf8.RuneLen(ch), attrs)
	}
	return merged
}

func (row SourceLine) NarrationText(start, end int) string {
	if start >= end {
		return ""
	}
	if len(row.Insertions) == 0 {
		return row.Text[start:end]
	}
	var text strings.Builder
	for i, r := range row.Text {
		pos := row.LogicalOffset(i)
		if pos >= end {
			break
		}
		size := utf8.RuneLen(r)
		logicalSize := row.LogicalOffset(i+size) - pos
		if pos >= start && logicalSize > 0 {
			if logicalSize != size && unicode.IsSpace(r) {
				text.WriteByte(' ')
			} else {
				text.WriteRune(r)
			}
		}
	}
	return text.String()
}

// A style can start or end inside a grapheme, such as a base letter
// followed by a combining mark in a separate inline run. Merge the styles
// on that whole cluster before display conversion or anchor measurement.
func (l Line) graphemeStyles(text string, styles []TextStyle) []TextStyle {
	if len(styles) == 0 || !l.linked || !strings.ContainsFunc(text, needsDisplayConversion) {
		return styles
	}
	var result []TextStyle
	clusters := uniseg.NewGraphemes(text)
	for len(styles) > 0 && clusters.Next() {
		start, end := clusters.Positions()
		for len(styles) > 0 && styles[0].End <= start {
			styles = styles[1:]
		}
		var attrs gocui.Attribute
		for _, style := range styles {
			if style.Start >= end {
				break
			}
			attrs |= style.Attributes
		}
		result = AppendStyle(result, start, end, attrs)
	}
	return result
}

// Alignment can prepend a margin or expand a single source space into a
// justified gap. Keep the margin outside the range and the whole gap inside.
func projectRanges(raw, text string, marks []TextStyle) []TextStyle {
	if len(marks) == 0 || raw == text {
		return marks
	}
	padding := leadingSpaces(text) - leadingSpaces(raw)
	if strings.HasSuffix(text, raw) {
		padding = len(text) - len(raw)
	}
	padding = max(0, padding)
	var result []TextStyle
	position := 0
	for i := padding; i < len(text) && position < len(raw) && len(marks) > 0; i++ {
		for len(marks) > 0 && marks[0].End <= position {
			marks = marks[1:]
		}
		if len(marks) > 0 && marks[0].Start <= position {
			result = AppendStyle(result, i, i+1, marks[0].Attributes)
		}
		if raw[position] == ' ' && text[i] == ' ' && i+1 < len(text) && text[i+1] == ' ' && position+1 < len(raw) && raw[position+1] != ' ' {
			continue
		}
		position++
	}
	return result
}
