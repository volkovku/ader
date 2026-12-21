package tui

import (
	"sort"
	"strings"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/history"

	"github.com/jroimartin/gocui"
	"github.com/rivo/uniseg"
)

type titleRole uint8

const (
	ordinaryText titleRole = iota
	authorText
	bookTitleText
)

type sourceLine struct {
	targets                           []string
	images                            []string
	startsWithCover                   bool
	imageOnly                         bool
	subheading, quotation             bool
	preformatted, bullet, separator   bool
	inset                             int
	titleRole                         titleRole
	chapter, chapterStart, chapterEnd bool
	text                              string
	styles                            []textStyle
	insertions                        []textInsertion
	spaceBefore                       bool
	indentFirstLine                   bool
	paragraph                         bool
}

func (row sourceLine) span() int {
	if row.imageOnly || row.separator {
		return 0
	}
	return row.logicalOffset(len(row.text)) + 1
}

type blockLayout struct {
	inset     int
	quotation bool
	bullet    *bool
}

func readingLines(b *book.Book) []sourceLine {
	var lines []sourceLine
	var pendingTargets []string
	var pendingImages []string
	addImage := func(id string) {
		if id != "" && id != b.CoverID {
			pendingImages = append(pendingImages, id)
		}
	}
	var previousKind book.BlockKind
	hasTitlePage := false
	var visit func([]book.Block, blockLayout)
	visitBlock := func(block book.Block, layout blockLayout) {
		if block.Kind == book.TitlePage {
			first := len(lines)
			visit(block.Children, layout)
			printed := titlePageLines(b, lines[first:])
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
				lines[i].chapter = true
			}
			if first < len(lines) {
				lines[first].chapterStart = true
				lines[len(lines)-1].chapterEnd = true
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
			lines = append(lines, sourceLine{separator: true, images: pendingImages})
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
		spaceBefore := len(lines) > 0 && lines[len(lines)-1].text != "" &&
			(previousKind == book.Paragraph || block.Kind == book.Paragraph)
		indentFirstLine := block.Kind == book.Paragraph || block.Kind == book.Heading
		preformatted := block.Kind == book.Preformatted
		p := sourceText{preserve: preformatted}
		flush := func() {
			text := p.text.String()
			row := sourceLine{
				targets: pendingTargets, images: pendingImages, subheading: block.Kind == book.Heading,
				quotation: layout.quotation || p.quotation, inset: layout.inset, preformatted: preformatted,
				text: text, styles: p.styles, insertions: p.logicalInsertions(), spaceBefore: spaceBefore && text != "",
				indentFirstLine: indentFirstLine, paragraph: block.Kind == book.Paragraph,
			}
			if p.quotation {
				row.inset += 3
			}
			if text != "" && layout.bullet != nil && *layout.bullet {
				row.bullet = true
				row.spaceBefore = len(lines) > 0 && lines[len(lines)-1].text != ""
				*layout.bullet = false
			}
			lines = append(lines, row)
			pendingTargets = nil
			pendingImages = nil
			spaceBefore = false
			indentFirstLine = false
			p = sourceText{preserve: preformatted}
		}
		for _, run := range block.Inlines {
			if run.ID != "" {
				pendingTargets = append(pendingTargets, run.ID)
			}
			switch run.Kind {
			case book.LineBreak:
				flush()
			case book.Image:
				addImage(run.ResourceID)
				if run.Text != "" {
					run.Text = "[" + run.Text + "]"
					p.write(run)
				}
			default:
				p.write(run)
			}
		}
		flush()
		previousKind = block.Kind
	}
	visit = func(blocks []book.Block, layout blockLayout) {
		for _, block := range blocks {
			first := len(lines)
			visitBlock(block, layout)
			if block.ID == "" {
				continue
			}
			if first == len(lines) {
				pendingTargets = append(pendingTargets, block.ID)
			} else {
				if block.Kind == book.Section && lines[first].separator {
					next := first
					for next < len(lines) && lines[next].separator {
						next++
					}
					if next < len(lines) && lines[next].chapterStart {
						first = next
					}
				}
				lines[first].targets = append(lines[first].targets, block.ID)
			}
		}
	}
	visit(b.Contents, blockLayout{})
	if !hasTitlePage {
		lines = append(titlePageLines(b, nil), lines...)
	}
	if len(pendingImages) != 0 {
		lines = append(lines, sourceLine{images: pendingImages, imageOnly: true})
	}
	if b.CoverID != "" {
		if len(lines) == 0 {
			lines = append(lines, sourceLine{imageOnly: true})
		}
		lines[0].images = append([]string{b.CoverID}, lines[0].images...)
		lines[0].startsWithCover = true
	}
	return lines
}

// Prefer the printed title page: a byline may use a different spelling from
// the catalog metadata. Fall back to metadata when the printed field is absent.
func titlePageLines(b *book.Book, printed []sourceLine) []sourceLine {
	title := strings.Join(strings.Fields(b.Title), " ")
	titleIndex := -1
	for i, row := range printed {
		if title != "" && strings.EqualFold(row.logicalText(), title) {
			titleIndex = i
			break
		}
	}
	var result []sourceLine
	hasAuthor, hasTitle := false, false
	for i, row := range printed {
		text := row.logicalText()
		if row.text == "" {
			result = append(result, row)
			continue
		}
		role := bookTitleText
		if titleIndex >= 0 && i < titleIndex {
			role = authorText
		}
		for _, author := range b.Authors {
			if strings.EqualFold(text, strings.Join(strings.Fields(author), " ")) {
				role = authorText
				break
			}
		}
		result = append(result, sourceLine{
			targets: row.targets, images: row.images, text: row.text, titleRole: role, styles: row.styles, insertions: row.insertions,
		})
		hasAuthor = hasAuthor || role == authorText
		hasTitle = hasTitle || role == bookTitleText
	}
	if !hasAuthor {
		authors := strings.Join(strings.Fields(strings.Join(b.Authors, ", ")), " ")
		if authors != "" {
			result = append([]sourceLine{{text: authors, titleRole: authorText}}, result...)
		}
	}
	if !hasTitle && title != "" {
		result = append(result, sourceLine{text: title, titleRole: bookTitleText})
	}
	return result
}

type line struct {
	image                 pageImage
	imageBlockRows        int // Set on the first row of an image block, including its margins.
	subheading, quotation bool
	titleRole             titleRole
	startsSourceLine      bool
	paragraph             bool
	continues             bool
	chapterStart          bool
	chapter               bool
	separator             bool
	offset                int
	text                  string
	styles                *[]textStyle
	speech                *[]speechRun
}

// wrap keeps source offsets so resizing the terminal can retain the passage.
func wrap(source []sourceLine, width, spacing, indent int, theme Theme) []line {
	if len(source) == 0 {
		return []line{{}}
	}
	var lines []line
	offset := 0
	for i := 0; i < len(source); {
		row := source[i]
		if row.imageOnly {
			i++
			continue
		}
		if row.separator {
			lines = append(lines, line{separator: true, text: strings.Repeat("*", min(3, width)), offset: max(0, offset-1)})
			i++
			continue
		}
		if row.chapter {
			end := chapterTitleEnd(source, i)
			heading, consumed := wrapChapter(source[i:end], width, offset, theme.Chapter)
			lines = append(lines, heading...)
			offset += consumed
			i = end
			continue
		}
		lineWidth := width
		switch row.titleRole {
		case authorText:
			lineWidth -= theme.Author.edgeIndent(width)
		case bookTitleText:
			lineWidth -= theme.BookTitle.edgeIndent(width)
		}
		if row.spaceBefore && (i == 0 || !source[i-1].chapterEnd) {
			for i := 0; i < spacing; i++ {
				lines = append(lines, line{offset: offset - 1})
			}
		}
		paragraph := row.text
		if paragraph == "" {
			lines = append(lines, line{offset: offset})
		}
		for start := 0; start < len(paragraph); {
			cluster, rest, _, state := uniseg.FirstGraphemeClusterInString(paragraph[start:], -1)
			size := paneTextWidth(cluster)
			room := max(0, lineWidth-size)
			left, right := row.inset, 0
			switch {
			case row.preformatted:
				left += 3
				right = 3
			case left == 0 && row.indentFirstLine && start == 0:
				left = indent
			}
			padding := min(left, room)
			limit := lineWidth - min(right, room-padding)
			end, cells, space := start, padding, -1
			for cluster != "" {
				if cluster == " " && !row.preformatted {
					space = end
				}
				if end > start && cells+size > limit {
					break
				}
				end += len(cluster)
				cells += size
				cluster, rest, _, state = uniseg.FirstGraphemeClusterInString(rest, state)
				size = paneTextWidth(cluster)
			}
			next := end
			if end < len(paragraph) && space > start {
				end, next = space, space+1
			}
			prefix := strings.Repeat(" ", padding)
			if row.bullet && start == 0 && padding >= 3 {
				prefix = prefix[:padding-2] + "- "
			}
			lines = append(lines, line{
				subheading: row.subheading, quotation: row.quotation, titleRole: row.titleRole,
				startsSourceLine: start == 0, offset: offset + row.logicalOffset(start),
				text: prefix + paragraph[start:end], styles: sliceStyles(row.styles, start, end, padding),
				speech:    row.speechRuns(start, end, padding, offset),
				paragraph: row.paragraph && row.inset == 0, continues: next < len(paragraph),
			})
			start = next
		}
		offset += row.span()
		i++
	}
	if len(lines) == 0 {
		return []line{{}}
	}
	return lines
}

// Reserve room for the title and its opening content on short pages.
func spaceChapterTitles(lines []line, height int, style ChapterStyle) []line {
	if style.SpaceAbove <= 0 && style.SpaceBelow <= 0 {
		return lines
	}
	var result []line
	for i := 0; i < len(lines); {
		first := lines[i]
		if !first.chapterStart {
			result = append(result, first)
			i++
			continue
		}
		end := i + 1
		for end < len(lines) && lines[end].chapter && !lines[end].chapterStart {
			end++
		}
		available := height - (end - i)
		below := 0
		if end < len(lines) {
			next := chapterOpening(lines, end)
			openingRows := 1
			if next < len(lines) {
				fit := next - end + max(1, lines[next].imageBlockRows)
				if fit <= available {
					openingRows = fit
				}
			}
			available -= openingRows
			below = min(max(0, style.SpaceBelow), max(0, available))
		}
		above := min(max(0, style.SpaceAbove), max(0, available-below))
		for n := 0; n < above; n++ {
			result = append(result, line{offset: first.offset, chapterStart: n == 0})
		}
		first.chapterStart = above == 0
		result = append(result, first)
		result = append(result, lines[i+1:end]...)
		for n := 0; n < below; n++ {
			result = append(result, line{offset: max(lines[end-1].offset, lines[end].offset-1)})
		}
		i = end
	}
	return result
}

func chapterOpening(lines []line, start int) int {
	for start < len(lines) {
		row := lines[start]
		if row.chapterStart || row.imageBlockRows > 0 || (!row.chapter && row.text != "") {
			break
		}
		start++
	}
	return start
}

// pageBoundaries includes a final sentinel so even a shortened page has an
// explicit end. Keep a chapter title with the first text row or image block.
func pageBoundaries(lines []line, height int) []int {
	starts := []int{0}
	start := 0
	for i, row := range lines {
		if i == start {
			continue
		}
		if i == start+height || row.imageBlockRows > start+height-i {
			starts = append(starts, i)
			start = i
			continue
		}
		if !row.chapterStart {
			continue
		}
		next := chapterOpening(lines, i+1)
		if next == len(lines) {
			continue
		}
		end := next + max(1, lines[next].imageBlockRows)
		if end > start+height && end-i <= height {
			starts = append(starts, i)
			start = i
		}
	}
	return append(starts, len(lines))
}

func (r *reader) paginate(width, height, visible int, theme Theme) {
	r.visible = visible
	r.paragraphStyle = theme.Paragraph
	r.pageForeground = theme.PageText
	r.subheadingColor, r.quotationColor = theme.SubheadingColor, theme.QuotationColor
	if r.imageBackground != theme.PageBackground {
		r.imageBackground = theme.PageBackground
		r.imageArt = nil
	}
	spacing := max(0, theme.ParagraphSpacing)
	indent := max(0, theme.ParagraphIndent)
	// Compare the styles after copying the new colors, which do not affect wrapping.
	r.chapterStyle.Color, r.authorStyle.Color, r.bookTitleStyle.Color = theme.Chapter.Color, theme.Author.Color, theme.BookTitle.Color
	rewrap := width != r.pageWidth || spacing != r.paragraphSpacing || indent != r.paragraphIndent ||
		theme.Chapter != r.chapterStyle || theme.Author != r.authorStyle || theme.BookTitle != r.bookTitleStyle
	if !rewrap && height == r.pageRows {
		return
	}
	if rewrap {
		r.paragraphSpacing = spacing
		r.paragraphIndent = indent
		r.chapterStyle = theme.Chapter
		r.authorStyle, r.bookTitleStyle = theme.Author, theme.BookTitle
		r.wrapped = wrap(r.sourceLines, width, spacing, indent, theme)
	}
	r.pageWidth, r.pageRows = width, height
	r.imageArt = nil
	r.lines = spaceChapterTitles(r.images.layout(r.sourceLines, r.wrapped, width, height, theme.Chapter), height, theme.Chapter)
	r.pageStarts = pageBoundaries(r.lines, height)
	r.totalPages = len(r.pageStarts) - 1
	r.currentPage = r.pageAtPosition(r.position)
}

func (r *reader) pagePosition(page int) history.Position {
	return r.linePosition(r.pageStarts[page-1])
}

func (r *reader) linePosition(index int) history.Position {
	offset := r.lines[index].offset
	return history.Position{Offset: offset, Row: index - r.firstLineAtOffset(offset)}
}

func (r *reader) firstLineAtOffset(offset int) int {
	return sort.Search(len(r.lines), func(i int) bool { return r.lines[i].offset >= offset })
}

func (r *reader) pageAtPosition(position history.Position) int {
	index := r.firstLineAtOffset(position.Offset)
	if index == len(r.lines) || r.lines[index].offset != position.Offset {
		index = max(0, index-1)
	} else if position.Row > 0 {
		end := sort.Search(len(r.lines), func(i int) bool { return r.lines[i].offset > position.Offset })
		index += min(position.Row, end-index-1)
	}
	return sort.Search(len(r.pageStarts), func(i int) bool { return r.pageStarts[i] > index })
}

func (l line) aligned(width int, alignment Alignment) string {
	text := l.text
	free := width - paneTextWidth(text)
	if free <= 0 {
		return text
	}
	switch alignment {
	case AlignCenter:
		return strings.Repeat(" ", free/2) + text
	case AlignRight:
		return strings.Repeat(" ", free) + text
	case AlignJustify:
		if l.paragraph && l.continues {
			words := strings.TrimLeft(text, " ")
			if l.startsSourceLine {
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

func clipPageText(text string, width int) string {
	if len(text) <= width || paneTextWidth(text) <= width {
		return text
	}
	clusters := uniseg.NewGraphemes(text)
	for clusters.Next() {
		width -= paneTextWidth(clusters.Str())
		if width < 0 {
			start, _ := clusters.Positions()
			return text[:start]
		}
	}
	return text
}

func (r *reader) formattedPageLine(row line, width int) (text string, color gocui.Attribute) {
	text = row.text
	switch {
	case row.titleRole != ordinaryText:
		style := r.bookTitleStyle
		if row.titleRole == authorText {
			style = r.authorStyle
		}
		margin := style.edgeIndent(width)
		row.text = clipPageText(row.text, width-margin)
		text = row.aligned(width-margin, style.Alignment)
		if style.Alignment == AlignLeft {
			text = strings.Repeat(" ", margin) + text
		}
		return text, style.Color
	case row.chapter:
		// An overwide heading row contains one source cluster. Uppercasing
		// may turn it into multiple rendered clusters; omit the whole row.
		if len(text) > width && paneTextWidth(text) > width {
			return "", r.chapterStyle.Color
		}
		return row.aligned(width, r.chapterStyle.Alignment), r.chapterStyle.Color
	case row.separator:
		text = row.aligned(width, AlignCenter)
		color = r.quotationColor
	case row.subheading:
		color = r.subheadingColor
	case row.quotation:
		color = r.quotationColor
		if row.paragraph {
			text = row.aligned(width, r.paragraphStyle.Alignment)
		}
	case row.paragraph:
		text = row.aligned(width, r.paragraphStyle.Alignment)
		color = r.paragraphStyle.Color
	}
	return clipPageText(text, width), color
}

func (r *reader) pageText(page, width int) string {
	if page < 1 || page > r.totalPages {
		return ""
	}
	var rows []string
	first := r.pageStarts[page-1]
	lines := r.lines[first:r.pageStarts[page]]
	showArt := r.graphics == nil && !r.opener.active && r.themePicker == nil && !r.helpOpen && r.chapterModal == nil
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if showArt && line.image.rows > 0 {
			art := r.renderImageArt(line.image)
			if len(art) > 0 {
				margin := strings.Repeat(" ", (width-line.image.cols)/2)
				for _, row := range art {
					rows = append(rows, margin+row)
				}
				i += len(art) - 1
				continue
			}
		}
		text, color := r.formattedPageLine(line, width)
		var highlights []textStyle
		if job := r.narration.job; job != nil {
			style := job.previewStyle
			if style == 0 {
				style = gocui.AttrReverse
			}
			highlights = line.speechStyles(job.highlight, style)
		}
		if s := r.selection; s != nil {
			start, end := s.span(first + i)
			text = styledLineWithSelection(text, line, color, r.pageForeground, highlights, start, end)
		} else {
			text = styledLine(text, line, color, r.pageForeground, highlights)
		}
		rows = append(rows, paneCells(text))
	}
	return strings.Join(rows, "\n")
}
