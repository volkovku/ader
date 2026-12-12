package tui

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"ader/internal/book"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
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
	titleRole                         titleRole
	chapter, chapterStart, chapterEnd bool
	text                              string
	spaceBefore                       bool
	indentFirstLine                   bool
	paragraph                         bool
}

func (row sourceLine) span() int {
	if row.imageOnly {
		return 0
	}
	return len(row.text) + 1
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
	var visit func([]book.Block, bool)
	visitBlock := func(block book.Block, quotation bool) {
		if block.Kind == book.TitlePage {
			first := len(lines)
			visit(block.Children, quotation)
			printed := titlePageLines(b, lines[first:])
			lines = append(lines[:first], printed...)
			hasTitlePage = true
			return
		}
		if block.Kind == book.ChapterTitle {
			first := len(lines)
			visit(block.Children, quotation)
			for i := first; i < len(lines); i++ {
				lines[i].chapter = true
			}
			if first < len(lines) {
				lines[first].chapterStart = true
				lines[len(lines)-1].chapterEnd = true
			}
			return
		}
		if block.Kind == book.Section || block.Kind == book.Quotation || block.Kind == book.List || block.Kind == book.ListItem {
			visit(block.Children, quotation || block.Kind == book.Quotation)
			return
		}
		if len(block.Inlines) == 1 && block.Inlines[0].Kind == book.Image && block.Inlines[0].Text == "" {
			addImage(block.Inlines[0].ResourceID)
			return
		}
		spaceBefore := len(lines) > 0 && lines[len(lines)-1].text != "" &&
			(previousKind == book.Paragraph || block.Kind == book.Paragraph)
		indentFirstLine := block.Kind == book.Paragraph || block.Kind == book.Heading
		var p strings.Builder
		flush := func() {
			text := strings.Join(strings.Fields(p.String()), " ")
			lines = append(lines, sourceLine{targets: pendingTargets, images: pendingImages, subheading: block.Kind == book.Heading, quotation: quotation, text: text, spaceBefore: spaceBefore && text != "", indentFirstLine: indentFirstLine, paragraph: block.Kind == book.Paragraph})
			pendingTargets = nil
			pendingImages = nil
			spaceBefore = false
			indentFirstLine = false
			p.Reset()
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
					p.WriteString("[" + run.Text + "]")
				}
			default:
				p.WriteString(run.Text)
			}
		}
		flush()
		previousKind = block.Kind
	}
	visit = func(blocks []book.Block, quotation bool) {
		for _, block := range blocks {
			first := len(lines)
			visitBlock(block, quotation)
			if block.ID == "" {
				continue
			}
			if first == len(lines) {
				pendingTargets = append(pendingTargets, block.ID)
			} else {
				lines[first].targets = append(lines[first].targets, block.ID)
			}
		}
	}
	visit(b.Contents, false)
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
		if title != "" && strings.EqualFold(row.text, title) {
			titleIndex = i
			break
		}
	}
	var result []sourceLine
	hasAuthor, hasTitle := false, false
	for i, row := range printed {
		if row.text == "" {
			result = append(result, row)
			continue
		}
		role := bookTitleText
		if titleIndex >= 0 && i < titleIndex {
			role = authorText
		}
		for _, author := range b.Authors {
			if strings.EqualFold(row.text, strings.Join(strings.Fields(author), " ")) {
				role = authorText
				break
			}
		}
		result = append(result, sourceLine{targets: row.targets, images: row.images, text: row.text, titleRole: role})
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
	offset                int
	text                  string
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
		padding := 0
		if row.indentFirstLine && paragraph != "" {
			first, _ := utf8.DecodeRuneInString(paragraph)
			padding = min(indent, max(0, width-max(1, runewidth.RuneWidth(first))))
		}
		for start := 0; start < len(paragraph); {
			end, cells, space := start, padding, -1
			for end < len(paragraph) {
				ch, n := utf8.DecodeRuneInString(paragraph[end:])
				if ch == ' ' {
					space = end
				}
				size := max(1, runewidth.RuneWidth(ch))
				if end > start && cells+size > lineWidth {
					break
				}
				end += n
				cells += size
			}
			next := end
			if end < len(paragraph) && space > start {
				end, next = space, space+1
			}
			lines = append(lines, line{subheading: row.subheading, quotation: row.quotation, titleRole: row.titleRole, startsSourceLine: start == 0, offset: offset + start, text: strings.Repeat(" ", padding) + paragraph[start:end], paragraph: row.paragraph, continues: next < len(paragraph)})
			padding = 0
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

func (r *reader) pagePosition(page int) int {
	return r.lines[r.pageStarts[page-1]].offset
}

func (r *reader) pageAtPosition(position int) int {
	index := sort.Search(len(r.lines), func(i int) bool { return r.lines[i].offset >= position })
	if index == len(r.lines) || r.lines[index].offset != position {
		index = max(0, index-1)
	}
	return sort.Search(len(r.pageStarts), func(i int) bool { return r.pageStarts[i] > index })
}

func (l line) aligned(width int, alignment Alignment) string {
	text := l.text
	free := width - runewidth.StringWidth(text)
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
			gaps := strings.Count(words, " ")
			if gaps > 0 {
				var out strings.Builder
				out.WriteString(text[:len(text)-len(words)])
				extra, remainder := free/gaps, free%gaps
				for _, ch := range words {
					out.WriteRune(ch)
					if ch == ' ' {
						out.WriteString(strings.Repeat(" ", extra))
						if remainder > 0 {
							out.WriteByte(' ')
							remainder--
						}
					}
				}
				return out.String()
			}
		}
	}
	return text
}

func (r *reader) pageText(page, width int) string {
	if page < 1 || page > r.totalPages {
		return ""
	}
	var rows []string
	lines := r.lines[r.pageStarts[page-1]:r.pageStarts[page]]
	showArt := r.graphics == nil && !r.opener.active && r.themePicker == nil && !r.helpOpen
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
		text := line.text
		var color gocui.Attribute
		switch {
		case line.titleRole != ordinaryText:
			style := r.bookTitleStyle
			if line.titleRole == authorText {
				style = r.authorStyle
			}
			margin := style.edgeIndent(width)
			text = line.aligned(width-margin, style.Alignment)
			if style.Alignment == AlignLeft {
				text = strings.Repeat(" ", margin) + text
			}
			color = style.Color
		case line.chapter:
			text = line.aligned(width, r.chapterStyle.Alignment)
			color = r.chapterStyle.Color
		case line.subheading:
			color = r.subheadingColor
		case line.quotation:
			color = r.quotationColor
			if line.paragraph {
				text = line.aligned(width, r.paragraphStyle.Alignment)
			}
		case line.paragraph:
			text = line.aligned(width, r.paragraphStyle.Alignment)
			color = r.paragraphStyle.Color
		}
		if color != gocui.ColorDefault {
			weight := ""
			if color&gocui.AttrBold != 0 {
				weight = ";1"
			}
			text = fmt.Sprintf("\x1b[38;5;%d%sm%s\x1b[0m", (color&^gocui.AttrBold)-1, weight, text)
		}
		rows = append(rows, paneCells(text))
	}
	return strings.Join(rows, "\n")
}
