package tui

import (
	"sort"
	"strings"
	"unicode/utf8"

	"ader/internal/book"

	"github.com/mattn/go-runewidth"
)

type sourceLine struct {
	text           string
	spaceBefore    bool
	paragraphStart bool
}

func readingLines(b *book.Book) []sourceLine {
	var lines []sourceLine
	var previousKind book.BlockKind
	var visit func([]book.Block)
	visit = func(blocks []book.Block) {
		for _, block := range blocks {
			if block.Kind == book.Section || block.Kind == book.Quotation || block.Kind == book.List || block.Kind == book.ListItem {
				visit(block.Children)
				continue
			}
			if len(block.Inlines) == 1 && block.Inlines[0].Kind == book.Image && block.Inlines[0].Text == "" {
				continue
			}
			spaceBefore := len(lines) > 0 && lines[len(lines)-1].text != "" &&
				(previousKind == book.Paragraph || block.Kind == book.Paragraph)
			paragraphStart := block.Kind == book.Paragraph
			var p strings.Builder
			flush := func() {
				text := strings.Join(strings.Fields(p.String()), " ")
				lines = append(lines, sourceLine{text: text, spaceBefore: spaceBefore && text != "", paragraphStart: paragraphStart})
				spaceBefore = false
				paragraphStart = false
				p.Reset()
			}
			for _, run := range block.Inlines {
				switch run.Kind {
				case book.LineBreak:
					flush()
				case book.Image:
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
	}
	visit(b.Contents)
	return lines
}

type line struct {
	offset int
	text   string
}

// wrap keeps source offsets so resizing the terminal can retain the passage.
func wrap(source []sourceLine, width, spacing, indent int) []line {
	if len(source) == 0 {
		return []line{{}}
	}
	var lines []line
	offset := 0
	for _, row := range source {
		if row.spaceBefore {
			for i := 0; i < spacing; i++ {
				lines = append(lines, line{offset: offset - 1})
			}
		}
		paragraph := row.text
		if paragraph == "" {
			lines = append(lines, line{offset: offset})
		}
		padding := 0
		if row.paragraphStart && paragraph != "" {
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
				if end > start && cells+size > width {
					break
				}
				end += n
				cells += size
			}
			next := end
			if end < len(paragraph) && space > start {
				end, next = space, space+1
			}
			lines = append(lines, line{offset + start, strings.Repeat(" ", padding) + paragraph[start:end]})
			padding = 0
			start = next
		}
		offset += len(paragraph) + 1
	}
	return lines
}

func (r *reader) paginate(width, height, visible int, theme Theme) {
	r.visible = visible
	spacing := max(0, theme.ParagraphSpacing)
	indent := max(0, theme.ParagraphIndent)
	rewrap := width != r.pageWidth || spacing != r.paragraphSpacing || indent != r.paragraphIndent
	if !rewrap && height == r.pageRows {
		return
	}
	anchor := 0
	if r.currentPage > 0 {
		anchor = r.lines[(r.currentPage-1)*r.pageRows].offset
	}
	if rewrap {
		r.paragraphSpacing = spacing
		r.paragraphIndent = indent
		r.lines = wrap(r.sourceLines, width, spacing, indent)
	}
	r.pageWidth, r.pageRows = width, height
	r.totalPages = (len(r.lines) + height - 1) / height
	index := sort.Search(len(r.lines), func(i int) bool { return r.lines[i].offset > anchor }) - 1
	r.currentPage = index/height + 1
}

func (r *reader) pageText(page int) string {
	if page < 1 || page > r.totalPages {
		return ""
	}
	start := (page - 1) * r.pageRows
	var rows []string
	for _, line := range r.lines[start:min(start+r.pageRows, len(r.lines))] {
		rows = append(rows, line.text)
	}
	return strings.Join(rows, "\n")
}
