package reader

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/tui/ui"

	"github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"
)

type TitleRole uint8

const (
	OrdinaryText TitleRole = iota
	AuthorText
	BookTitleText
)

type SourceLine struct {
	linkOffset                        int
	links                             []sourceLink
	Targets                           []string
	Images                            []string
	StartsWithCover                   bool
	ImageOnly                         bool
	Subheading, Quotation             bool
	Preformatted, Bullet, Separator   bool
	Inset                             int
	TitleRole                         TitleRole
	Chapter, ChapterStart, ChapterEnd bool
	Text                              string
	Styles                            []TextStyle
	Insertions                        []TextInsertion
	SpaceBefore                       bool
	IndentFirstLine                   bool
	Paragraph                         bool
	selectionBlock                    int
	copyEdits                         []copyEdit
	copyRaw                           bool
	copyImageBlock                    bool
}

func (row SourceLine) copiesRawText() bool {
	return !row.Chapter && (row.Preformatted || row.copyRaw)
}

func (row SourceLine) Span() int {
	if row.ImageOnly || row.Separator {
		return 0
	}
	return row.LogicalOffset(len(row.Text)) + 1
}

type blockLayout struct {
	inset     int
	quotation bool
	bullet    *bool
}

func ReadingLines(b *book.Book) []SourceLine {
	return readingLines(b, nil)
}

func readingLines(b *book.Book, targets linkTargets) []SourceLine {
	var lines []SourceLine
	var pendingTargets []string
	var pendingImages []string
	addImage := func(id string) {
		if id != "" && id != b.CoverID {
			pendingImages = append(pendingImages, id)
		}
	}
	var previousKind book.BlockKind
	selectionBlock := 0
	hasTitlePage := false
	var visit func([]book.Block, blockLayout)
	visitBlock := func(block book.Block, layout blockLayout) {
		if block.Kind == book.TitlePage {
			first := len(lines)
			visit(block.Children, layout)
			printed, prefix := titlePageLines(b, lines[first:])
			targets.shift(first, prefix)
			lines = append(lines[:first], printed...)
			hasTitlePage = true
			return
		}
		if block.Kind == book.ChapterTitle {
			first := len(lines)
			visit(block.Children, layout)
			if layout.bullet != nil {
				return
			}
			for i := first; i < len(lines); i++ {
				if lines[i].copiesRawText() {
					lines[i].copyEdits = lines[i].normalizedCopyEdits(lines[i].copyEdits)
				}
				lines[i].Chapter = true
			}
			if first < len(lines) {
				lines[first].ChapterStart = true
				lines[len(lines)-1].ChapterEnd = true
			}
			return
		}
		switch block.Kind {
		case book.Quotation, book.Definition:
			layout.inset += 3
			layout.quotation = layout.quotation || block.Kind == book.Quotation
		case book.ListItem:
			layout.inset += 3
			bullet := true
			layout.bullet = &bullet
		case book.Separator:
			lines = append(lines, SourceLine{Separator: true, Images: pendingImages})
			pendingImages = nil
			return
		}
		switch block.Kind {
		case book.Section, book.Quotation, book.Definition, book.List, book.ListItem:
			visit(block.Children, layout)
			return
		}
		if len(block.Inlines) == 1 && block.Inlines[0].Kind == book.Image && block.Inlines[0].Text == "" {
			addImage(block.Inlines[0].ResourceID)
			return
		}
		spaceBefore := len(lines) > 0 && lines[len(lines)-1].Text != "" &&
			(previousKind == book.Paragraph || block.Kind == book.Paragraph)
		indentFirstLine := block.Kind == book.Paragraph || block.Kind == book.Heading
		preformatted := block.Kind == book.Preformatted
		selectionBlock++
		p := sourceText{preserve: preformatted}
		imagesOnly, hasImage := true, false
		flush := func() {
			text := p.text.String()
			p.recordCopySpaces(len(text), len(text), false)
			row := SourceLine{
				links:   p.links,
				Targets: pendingTargets, Images: pendingImages, Subheading: block.Kind == book.Heading,
				Quotation: layout.quotation || p.quotation, Inset: layout.inset, Preformatted: preformatted,
				Text: text, Styles: p.styles, Insertions: p.logicalInsertions(), SpaceBefore: spaceBefore && text != "",
				IndentFirstLine: indentFirstLine, Paragraph: block.Kind == book.Paragraph,
				selectionBlock: selectionBlock, copyImageBlock: imagesOnly && hasImage,
			}
			if preformatted {
				row.copyEdits = p.copyEdits
			} else {
				row.copyEdits = row.normalizedCopyEdits(p.copyEdits)
			}
			if p.quotation {
				row.Inset += 3
			}
			if text != "" && layout.bullet != nil && *layout.bullet {
				row.Bullet = true
				row.SpaceBefore = len(lines) > 0 && lines[len(lines)-1].Text != ""
				*layout.bullet = false
			}
			lines = append(lines, row)
			pendingTargets = nil
			pendingImages = nil
			spaceBefore = false
			indentFirstLine = false
			p = sourceText{preserve: preformatted}
		}
		var anchors []*linkTarget
		for _, run := range block.Inlines {
			if run.ID != "" {
				pendingTargets = append(pendingTargets, run.ID)
				if target := targets.add(run.ID, len(lines), p.text.Len()); target != nil {
					anchors = append(anchors, target)
				}
			}
			switch run.Kind {
			case book.LineBreak:
				imagesOnly = false
				flush()
			case book.Image:
				hasImage = true
				addImage(run.ResourceID)
				if run.Text != "" {
					p.writeImageLabel(run)
				}
			case book.Superscript, book.Subscript, book.ScriptEnd:
				p.write(run)
			default:
				if imagesOnly && (run.Kind != book.Text ||
					preformatted && run.Text != "" ||
					strings.ContainsFunc(run.Text, func(ch rune) bool { return !collapsibleCopySpace(ch) })) {
					imagesOnly = false
				}
				p.write(run)
			}
		}
		flush()
		for _, anchor := range anchors {
			anchor.end = len(lines)
		}
		previousKind = block.Kind
	}
	visit = func(blocks []book.Block, layout blockLayout) {
		for _, block := range blocks {
			first := len(lines)
			target := targets.add(block.ID, first, 0)
			visitBlock(block, layout)
			if target != nil {
				target.end = len(lines)
			}
			if block.ID == "" {
				continue
			}
			if first == len(lines) {
				pendingTargets = append(pendingTargets, block.ID)
			} else {
				if block.Kind == book.Section && lines[first].Separator {
					next := first
					for next < len(lines) && lines[next].Separator {
						next++
					}
					if next < len(lines) && lines[next].ChapterStart {
						first = next
					}
				}
				lines[first].Targets = append(lines[first].Targets, block.ID)
			}
		}
	}
	visit(b.Contents, blockLayout{})
	if !hasTitlePage {
		title, _ := titlePageLines(b, nil)
		targets.shift(0, len(title))
		lines = append(title, lines...)
	}
	if len(pendingImages) != 0 {
		lines = append(lines, SourceLine{Images: pendingImages, ImageOnly: true})
	}
	if b.CoverID != "" {
		if len(lines) == 0 {
			lines = append(lines, SourceLine{ImageOnly: true})
		}
		lines[0].Images = append([]string{b.CoverID}, lines[0].Images...)
		lines[0].StartsWithCover = true
	}
	return lines
}

// Prefer the printed title page: a byline may use a different spelling from
// the catalog metadata. Fall back to metadata when the printed field is absent.
func titlePageLines(b *book.Book, printed []SourceLine) ([]SourceLine, int) {
	title := strings.Join(strings.Fields(b.Title), " ")
	titleIndex := -1
	for i, row := range printed {
		if title != "" && strings.EqualFold(row.LogicalText(), title) {
			titleIndex = i
			break
		}
	}
	var result []SourceLine
	hasAuthor, hasTitle := false, false
	for i, row := range printed {
		text := row.LogicalText()
		if row.Text == "" {
			result = append(result, row)
			continue
		}
		role := BookTitleText
		if titleIndex >= 0 && i < titleIndex {
			role = AuthorText
		}
		for _, author := range b.Authors {
			if strings.EqualFold(text, strings.Join(strings.Fields(author), " ")) {
				role = AuthorText
				break
			}
		}
		result = append(result, SourceLine{
			links:   row.links,
			Targets: row.Targets, Images: row.Images, Text: row.Text, TitleRole: role, Styles: row.Styles, Insertions: row.Insertions,
			selectionBlock: row.selectionBlock, copyEdits: row.copyEdits, copyRaw: row.copiesRawText(),
			copyImageBlock: row.copyImageBlock,
		})
		hasAuthor = hasAuthor || role == AuthorText
		hasTitle = hasTitle || role == BookTitleText
	}
	if !hasAuthor {
		authors := strings.Join(strings.Fields(strings.Join(b.Authors, ", ")), " ")
		if authors != "" {
			result = append([]SourceLine{{Text: authors, TitleRole: AuthorText}}, result...)
		}
	}
	prefix := len(result) - len(printed)
	if !hasTitle && title != "" {
		result = append(result, SourceLine{Text: title, TitleRole: BookTitleText})
	}
	return result, prefix
}

type Line struct {
	linked                bool
	Image                 PageImage
	ImageBlockRows        int // Set on the first row of an image block, including its margins.
	Subheading, Quotation bool
	TitleRole             TitleRole
	StartsSourceLine      bool
	Paragraph             bool
	Continues             bool
	ChapterStart          bool
	Chapter               bool
	Separator             bool
	Offset                int
	Text                  string
	Styles                *[]TextStyle
	Speech                *[]SpeechRun
	selectionBlock        int
	preformatted          *preformattedCopy
}

// Normalized logical offsets cannot identify every caret in preformatted text.
type preformattedCopy struct {
	start, padding int
}

// A tooltip can cover any row of a linked book. Use the same cell layout
// throughout the book so a redraw never starts midway through a grapheme.
func bookLayout(source []SourceLine) Line {
	for _, row := range source {
		if len(row.links) > 0 {
			return Line{linked: true}
		}
	}
	return Line{}
}

// On linked books the terminal uses a composable glyph or an explicit fallback.
// Keep the original byte offsets for search, speech and copying.
func (l Line) displayText(text string) string {
	if !l.linked {
		return text
	}
	if strings.ContainsFunc(text, needsDisplayConversion) {
		return ui.DisplayText(text)
	}
	return text
}

func needsDisplayConversion(ch rune) bool {
	return ch >= 128 && (unicode.IsMark(ch) || unicode.Is(unicode.Cf, ch) || runewidth.RuneWidth(ch) == 0)
}

func (l Line) displayWidth(text string) int {
	return ui.PaneTextWidth(l.displayText(text))
}

// Wrap keeps source offsets so resizing the terminal can retain the passage.
func Wrap(source []SourceLine, width, spacing, indent int, theme ui.Theme) []Line {
	if len(source) == 0 {
		return []Line{{}}
	}
	layout := bookLayout(source)
	var lines []Line
	offset := 0
	for i := 0; i < len(source); {
		row := source[i]
		if row.ImageOnly {
			i++
			continue
		}
		if row.Separator {
			lines = append(lines, Line{Separator: true, Text: strings.Repeat("*", min(3, width)), Offset: max(0, offset-1)})
			i++
			continue
		}
		block := row.selectionBlock
		if block == 0 {
			// A synthetic title or a standalone source row is its own block.
			block = -i - 1
		}
		if row.Chapter {
			end := ChapterTitleEnd(source, i)
			heading, consumed := layout.wrapChapter(source[i:end], width, offset, theme.Chapter)
			for index := range heading {
				heading[index].selectionBlock = block
			}
			lines = append(lines, heading...)
			offset += consumed
			i = end
			continue
		}
		lineWidth := width
		switch row.TitleRole {
		case AuthorText:
			lineWidth -= theme.Author.EdgeIndent(width)
		case BookTitleText:
			lineWidth -= theme.BookTitle.EdgeIndent(width)
		}
		if row.SpaceBefore && (i == 0 || !source[i-1].ChapterEnd) {
			for i := 0; i < spacing; i++ {
				lines = append(lines, Line{Offset: offset - 1})
			}
		}
		paragraph := row.Text
		if paragraph == "" {
			lines = append(lines, Line{Offset: offset})
		}
		for start := 0; start < len(paragraph); {
			cluster, rest, _, state := uniseg.FirstGraphemeClusterInString(paragraph[start:], -1)
			size := layout.displayWidth(cluster)
			room := max(0, lineWidth-size)
			left, right := row.Inset, 0
			switch {
			case row.Preformatted:
				left += 3
				right = 3
			case left == 0 && row.IndentFirstLine && start == 0:
				left = indent
			}
			padding := min(left, room)
			limit := lineWidth - min(right, room-padding)
			end, cells, space := start, padding, -1
			for cluster != "" {
				if cluster == " " && !row.Preformatted {
					space = end
				}
				if end > start && cells+size > limit {
					break
				}
				end += len(cluster)
				cells += size
				cluster, rest, _, state = uniseg.FirstGraphemeClusterInString(rest, state)
				size = layout.displayWidth(cluster)
			}
			next := end
			if end < len(paragraph) && space > start {
				end, next = space, space+1
			}
			prefix := strings.Repeat(" ", padding)
			if row.Bullet && start == 0 && padding >= 3 {
				prefix = prefix[:padding-2] + "- "
			}
			line := Line{
				linked:     layout.linked,
				Subheading: row.Subheading, Quotation: row.Quotation, TitleRole: row.TitleRole,
				StartsSourceLine: start == 0, Offset: offset + row.LogicalOffset(start),
				Text: prefix + paragraph[start:end], Styles: SliceStyles(row.Styles, start, end, padding),
				Speech:    row.SpeechRuns(start, end, padding, offset),
				Paragraph: row.Paragraph && row.Inset == 0, Continues: next < len(paragraph),
				selectionBlock: block,
			}
			if row.copiesRawText() && len(row.Insertions) != 0 {
				line.preformatted = &preformattedCopy{start: start, padding: padding}
			}
			lines = append(lines, line)
			start = next
		}
		offset += row.Span()
		i++
	}
	if len(lines) == 0 {
		return []Line{{}}
	}
	return lines
}

// Reserve room for the title and its opening content on short pages.
func SpaceChapterTitles(lines []Line, height int, style ui.ChapterStyle) []Line {
	if style.SpaceAbove <= 0 && style.SpaceBelow <= 0 {
		return lines
	}
	var result []Line
	for i := 0; i < len(lines); {
		first := lines[i]
		if !first.ChapterStart {
			result = append(result, first)
			i++
			continue
		}
		end := i + 1
		for end < len(lines) && lines[end].Chapter && !lines[end].ChapterStart {
			end++
		}
		available := height - (end - i)
		below := 0
		if end < len(lines) {
			next := chapterOpening(lines, end)
			openingRows := 1
			if next < len(lines) {
				fit := next - end + max(1, lines[next].ImageBlockRows)
				if fit <= available {
					openingRows = fit
				}
			}
			available -= openingRows
			below = min(max(0, style.SpaceBelow), max(0, available))
		}
		above := min(max(0, style.SpaceAbove), max(0, available-below))
		for n := 0; n < above; n++ {
			result = append(result, Line{Offset: first.Offset, ChapterStart: n == 0})
		}
		first.ChapterStart = above == 0
		result = append(result, first)
		result = append(result, lines[i+1:end]...)
		for n := 0; n < below; n++ {
			result = append(result, Line{Offset: max(lines[end-1].Offset, lines[end].Offset-1)})
		}
		i = end
	}
	return result
}

func chapterOpening(lines []Line, start int) int {
	for start < len(lines) {
		row := lines[start]
		if row.ChapterStart || row.ImageBlockRows > 0 || (!row.Chapter && row.Text != "") {
			break
		}
		start++
	}
	return start
}

// pageBoundaries includes a final sentinel so even a shortened page has an
// explicit end. Keep a chapter title with the first text row or image block.
func PageBoundaries(lines []Line, height int) []int {
	starts := []int{0}
	start := 0
	for i, row := range lines {
		if i == start {
			continue
		}
		if i == start+height || row.ImageBlockRows > start+height-i {
			starts = append(starts, i)
			start = i
			continue
		}
		if !row.ChapterStart {
			continue
		}
		next := chapterOpening(lines, i+1)
		if next == len(lines) {
			continue
		}
		end := next + max(1, lines[next].ImageBlockRows)
		if end > start+height && end-i <= height {
			starts = append(starts, i)
			start = i
		}
	}
	return append(starts, len(lines))
}

func (r *ReaderPresenter) Paginate(width, height, visible int, theme ui.Theme) {
	r.Visible = visible
	r.ParagraphStyle = theme.Paragraph
	if r.PageTheme.PageBackground != theme.PageBackground {
		r.ImageRevision++
	}
	r.PageTheme = theme
	spacing := max(0, theme.ParagraphSpacing)
	indent := max(0, theme.ParagraphIndent)
	// Compare the styles after copying the new colors, which do not affect wrapping.
	r.ChapterStyle.Color, r.AuthorStyle.Color, r.BookTitleStyle.Color = theme.Chapter.Color, theme.Author.Color, theme.BookTitle.Color
	rewrap := width != r.PageWidth || spacing != r.ParagraphSpacing || indent != r.ParagraphIndent ||
		theme.Chapter != r.ChapterStyle || theme.Author != r.AuthorStyle || theme.BookTitle != r.BookTitleStyle
	if !rewrap && height == r.PageRows {
		return
	}
	if rewrap {
		r.ParagraphSpacing = spacing
		r.ParagraphIndent = indent
		r.ChapterStyle = theme.Chapter
		r.AuthorStyle, r.BookTitleStyle = theme.Author, theme.BookTitle
		r.Wrapped = Wrap(r.SourceLines, width, spacing, indent, theme)
	}
	r.PageWidth, r.PageRows = width, height
	r.ImageRevision++
	r.Lines = SpaceChapterTitles(r.Images.Layout(r.SourceLines, r.Wrapped, width, height, theme.Chapter), height, theme.Chapter)
	r.PageStarts = PageBoundaries(r.Lines, height)
	r.TotalPages = len(r.PageStarts) - 1
	r.CurrentPage = r.PageAtPosition(r.Position)
}

func (r *ReaderPresenter) PagePosition(page int) history.Position {
	return r.LinePosition(r.PageStarts[page-1])
}

func (r *ReaderPresenter) LinePosition(index int) history.Position {
	offset := r.Lines[index].Offset
	return history.Position{Offset: offset, Row: index - r.FirstLineAtOffset(offset)}
}

func (r *ReaderPresenter) FirstLineAtOffset(offset int) int {
	return sort.Search(len(r.Lines), func(i int) bool { return r.Lines[i].Offset >= offset })
}

func (r *ReaderPresenter) PageAtPosition(position history.Position) int {
	index := r.FirstLineAtOffset(position.Offset)
	if index == len(r.Lines) || r.Lines[index].Offset != position.Offset {
		index = max(0, index-1)
	} else if position.Row > 0 {
		end := sort.Search(len(r.Lines), func(i int) bool { return r.Lines[i].Offset > position.Offset })
		index += min(position.Row, end-index-1)
	}
	return sort.Search(len(r.PageStarts), func(i int) bool { return r.PageStarts[i] > index })
}

func (l Line) Aligned(width int, alignment ui.Alignment) string {
	text := l.Text
	free := width - l.displayWidth(text)
	if free <= 0 {
		return text
	}
	switch alignment {
	case ui.AlignCenter:
		return strings.Repeat(" ", free/2) + text
	case ui.AlignRight:
		return strings.Repeat(" ", free) + text
	case ui.AlignJustify:
		if l.Paragraph && l.Continues {
			words := strings.TrimLeft(text, " ")
			if l.StartsSourceLine {
				mark, size := utf8.DecodeRuneInString(words)
				if strings.ContainsRune("-–—", mark) && strings.HasPrefix(words[size:], " ") {
					words = words[size+1:]
				}
			}
			clusters := uniseg.NewGraphemes(words)
			gaps := 0
			for clusters.Next() {
				if clusters.Str() == " " {
					gaps++
				}
			}
			if gaps == 0 {
				return text
			}
			var out strings.Builder
			out.Grow(len(text) + free)
			out.WriteString(text[:len(text)-len(words)])
			extra, remainder := free/gaps, free%gaps
			clusters.Reset()
			for clusters.Next() {
				cluster := clusters.Str()
				out.WriteString(cluster)
				if cluster == " " {
					for i := 0; i < extra; i++ {
						out.WriteByte(' ')
					}
					if remainder > 0 {
						out.WriteByte(' ')
						remainder--
					}
				}
			}
			return out.String()
		}
	}
	return text
}

func ClipPageText(text string, width int) string { return (Line{}).clipText(text, width) }

func (l Line) clipText(text string, width int) string {
	if (!l.linked && len(text) <= width) || l.displayWidth(text) <= width {
		return text
	}
	clusters := uniseg.NewGraphemes(text)
	for clusters.Next() {
		width -= l.displayWidth(clusters.Str())
		if width < 0 {
			start, _ := clusters.Positions()
			return text[:start]
		}
	}
	return text
}

func (r *ReaderPresenter) TitleStyle(role TitleRole) ui.TitleStyle {
	if role == AuthorText {
		return r.AuthorStyle
	}
	return r.BookTitleStyle
}

func (r *ReaderPresenter) ReadingRowText(row Line, width int) string {
	text := row.Text
	switch {
	case row.TitleRole != OrdinaryText:
		style := r.TitleStyle(row.TitleRole)
		margin := style.EdgeIndent(width)
		row.Text = row.clipText(row.Text, width-margin)
		text = row.Aligned(width-margin, style.Alignment)
		if style.Alignment == ui.AlignLeft {
			text = strings.Repeat(" ", margin) + text
		}
		return text
	case row.Chapter:
		// An overwide heading row contains one source cluster. Uppercasing
		// may turn it into multiple rendered clusters; omit the whole row.
		if row.displayWidth(text) > width {
			return ""
		}
		return row.Aligned(width, r.ChapterStyle.Alignment)
	case row.Separator:
		text = row.Aligned(width, ui.AlignCenter)
	case row.Paragraph && !row.Subheading:
		text = row.Aligned(width, r.ParagraphStyle.Alignment)
	}
	return row.clipText(text, width)
}
