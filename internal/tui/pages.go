package tui

import (
	"sort"
	"strings"
	"unicode/utf8"

	"ader/internal/book"

	"github.com/mattn/go-runewidth"
)

func readingText(b *book.Book) string {
	var paragraphs []string
	var visit func([]book.Block)
	visit = func(blocks []book.Block) {
		for _, block := range blocks {
			if block.Kind == book.Section || block.Kind == book.Quotation || block.Kind == book.List || block.Kind == book.ListItem {
				visit(block.Children)
				continue
			}
			var p strings.Builder
			for _, run := range block.Inlines {
				switch run.Kind {
				case book.LineBreak:
					paragraphs = append(paragraphs, strings.Join(strings.Fields(p.String()), " "))
					p.Reset()
				case book.Image:
					if run.Text != "" {
						p.WriteString("[" + run.Text + "]")
					}
				default:
					p.WriteString(run.Text)
				}
			}
			if len(block.Inlines) == 1 && block.Inlines[0].Kind == book.Image && p.Len() == 0 {
				continue
			}
			// FB2 paragraph whitespace is collapsible. Explicit blank paragraphs
			// remain as empty lines.
			paragraphs = append(paragraphs, strings.Join(strings.Fields(p.String()), " "))
		}
	}
	visit(b.Contents)
	return strings.Join(paragraphs, "\n")
}

type line struct {
	offset int
	text   string
}

// wrap keeps source offsets so resizing the terminal can retain the passage.
func wrap(text string, width int) []line {
	var lines []line
	offset := 0
	for _, paragraph := range strings.Split(text, "\n") {
		if paragraph == "" {
			lines = append(lines, line{offset: offset})
		}
		for start := 0; start < len(paragraph); {
			end, cells, space := start, 0, -1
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
			lines = append(lines, line{offset + start, paragraph[start:end]})
			start = next
		}
		offset += len(paragraph) + 1
	}
	return lines
}

func (r *reader) paginate(width, height, visible int) {
	r.visible = visible
	if width == r.pageWidth && height == r.pageRows {
		return
	}
	anchor := 0
	if r.currentPage > 0 {
		anchor = r.lines[(r.currentPage-1)*r.pageRows].offset
	}
	if width != r.pageWidth {
		r.lines = wrap(r.text, width)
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
