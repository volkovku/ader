package epub

import (
	"slices"
	"strings"

	"ader/internal/book"

	"golang.org/x/net/html"
)

type contentReader struct {
	member string
	images map[string]bool
	titles map[string]string
}

func (r contentReader) blocks(node *html.Node, style book.Inline) []book.Block {
	var blocks []book.Block
	var pending []book.Inline
	flush := func() {
		for _, run := range pending {
			if run.Kind != book.Text || run.ID != "" || strings.TrimSpace(run.Text) != "" {
				blocks = append(blocks, book.Block{Kind: book.Paragraph, Inlines: pending})
				break
			}
		}
		pending = nil
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode {
			pending = r.appendInline(pending, child, style)
			continue
		}
		if skipContent(child) {
			continue
		}
		kind, isBlock := blockKind(child)
		if !isBlock && !hasBlockDescendant(child) {
			pending = r.appendInline(pending, child, style)
			continue
		}
		flush()
		block := book.Block{Kind: kind, ID: r.nodeID(child)}
		switch kind {
		case book.Paragraph, book.Heading:
			block.Inlines = r.inlines(child, style)
		case book.Preformatted:
			block.Inlines = explicitLines(r.inlines(child, style))
		case book.Separator:
		case book.ChapterTitle:
			block.Children = []book.Block{{Kind: book.Heading, Inlines: r.inlines(child, style)}}
		default:
			block.Children = r.blocks(child, r.inlineStyle(child, style))
		}
		if len(block.Inlines) != 0 || len(block.Children) != 0 || block.ID != "" || kind == book.Separator {
			if title := r.titles[block.ID]; title != "" {
				blocks = append(blocks, formatChapterTitle([]book.Block{block}, title)...)
			} else {
				blocks = append(blocks, block)
			}
		}
	}
	flush()
	return blocks
}

// Promote source paragraphs only when they match the TOC label at this target.
// Keep their text, anchors and line breaks for stable reading positions.
func formatChapterTitle(blocks []book.Block, title string) []book.Block {
	if title == "" {
		return blocks
	}
	start := 0
	for start < len(blocks) && blocks[start].Kind == book.Separator {
		start++
	}
	if start == len(blocks) {
		return blocks
	}
	if blocks[start].Kind == book.Section {
		blocks[start].Children = formatChapterTitle(blocks[start].Children, title)
		return blocks
	}

	var heading strings.Builder
	match := strings.ToLower(title)
	for i, block := range blocks[start:] {
		if block.Kind != book.Paragraph && block.Kind != book.Heading {
			break
		}
		if i > 0 {
			heading.WriteByte(' ')
		}
		for _, run := range block.Inlines {
			switch run.Kind {
			case book.Text, book.Image:
				heading.WriteString(run.Text)
			case book.LineBreak:
				heading.WriteByte(' ')
			}
		}
		candidate := strings.ToLower(normalText(heading.String()))
		if candidate == match {
			end := start + i + 1
			children := append([]book.Block(nil), blocks[start:end]...)
			for j := range children {
				children[j].Kind = book.Heading
			}
			prefix := append(blocks[:start:start], book.Block{Kind: book.ChapterTitle, Children: children})
			return append(prefix, blocks[end:]...)
		}
		if candidate == "" || !strings.HasPrefix(match, candidate+" ") {
			break
		}
	}
	return blocks
}

func blockKind(node *html.Node) (book.BlockKind, bool) {
	switch node.Data {
	case "p", "figcaption", "td", "th", "caption":
		return book.Paragraph, true
	case "pre":
		return book.Preformatted, true
	case "hr":
		return book.Separator, true
	case "h1", "h2":
		return book.ChapterTitle, true
	case "h3", "h4", "h5", "h6":
		return book.Heading, true
	case "article", "aside", "div", "section", "header", "footer", "main", "figure",
		"blockquote", "ul", "ol", "li", "dl", "dt", "dd", "table", "thead", "tbody", "tfoot", "tr",
		"svg", "g":
		return containerKind(node), true
	default:
		return book.Section, false
	}
}

func hasBlockDescendant(node *html.Node) bool {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && !skipContent(child) {
			if _, block := blockKind(child); block || hasBlockDescendant(child) {
				return true
			}
		}
	}
	return false
}

func containerKind(node *html.Node) book.BlockKind {
	switch node.Data {
	case "blockquote":
		return book.Quotation
	case "ul", "ol", "dl":
		return book.List
	case "li":
		return book.ListItem
	case "dt", "dd":
		return book.Definition
	}
	if hasWord(attr(node, "epub:type"), "titlepage") {
		return book.TitlePage
	}
	return book.Section
}

func skipContent(node *html.Node) bool {
	switch node.Data {
	case "script", "style", "template", "metadata":
		return true
	case "nav":
		kind := attr(node, "epub:type")
		if hasWord(kind, "toc") || hasWord(kind, "landmarks") || hasWord(kind, "page-list") ||
			hasWord(attr(node, "role"), "doc-toc") {
			return true
		}
	}
	for _, attr := range node.Attr {
		if attr.Key == "hidden" {
			return true
		}
	}
	return false
}

func (r contentReader) inlines(node *html.Node, style book.Inline) []book.Inline {
	var runs []book.Inline
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		runs = r.appendInline(runs, child, style)
	}
	return runs
}

func (r contentReader) appendInline(runs []book.Inline, node *html.Node, style book.Inline) []book.Inline {
	if node.Type == html.TextNode {
		style.Text = node.Data
		return append(runs, style)
	}
	if node.Type != html.ElementNode || skipContent(node) {
		return runs
	}
	id := r.nodeID(node)
	if id != "" {
		runs = append(runs, book.Inline{ID: id})
	}
	switch node.Data {
	case "br":
		return append(runs, book.Inline{Kind: book.LineBreak})
	case "img", "image":
		href := attr(node, "src")
		if href == "" {
			href = attr(node, "href")
		}
		member, _, ok := resolveReference(r.member, href)
		if ok {
			r.images[member] = true
		}
		return append(runs, book.Inline{Kind: book.Image, Text: attr(node, "alt"), ResourceID: member, Link: style.Link})
	}
	style = r.inlineStyle(node, style)
	start := len(runs)
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		runs = r.appendInline(runs, child, style)
	}
	if (node.Data == "sup" || node.Data == "sub") && book.HasScriptContent(runs[start:]) {
		marker := style
		marker.Kind = book.Superscript
		if node.Data == "sub" {
			marker.Kind = book.Subscript
		}
		runs = slices.Insert(runs, start, marker)
		marker.Kind = book.ScriptEnd
		runs = append(runs, marker)
	}
	return runs
}

func (r contentReader) inlineStyle(node *html.Node, style book.Inline) book.Inline {
	switch node.Data {
	case "em", "i":
		style.Emphasis = true
	case "strong", "b":
		style.Strong = true
	case "q":
		style.Quotation = true
	case "a":
		href := attr(node, "href")
		style.Link = href
		if member, fragment, ok := resolveReference(r.member, href); ok {
			style.Link = "#" + targetID(member, fragment)
		}
	}
	return style
}

func (r contentReader) nodeID(node *html.Node) string {
	id := attr(node, "id")
	if id == "" && node.Data == "a" {
		id = attr(node, "name")
	}
	if id == "" {
		return ""
	}
	return targetID(r.member, id)
}

func explicitLines(runs []book.Inline) []book.Inline {
	var lines []book.Inline
	for _, run := range runs {
		if run.Kind != book.Text {
			lines = append(lines, run)
			continue
		}
		for i, text := range strings.Split(run.Text, "\n") {
			if i > 0 {
				lines = append(lines, book.Inline{Kind: book.LineBreak})
			}
			run.Text = text
			lines = append(lines, run)
		}
	}
	return lines
}

func firstElement(node *html.Node, name string) *html.Node {
	if node.Type == html.ElementNode && node.Data == name {
		return node
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if match := firstElement(child, name); match != nil {
			return match
		}
	}
	return nil
}

func attr(node *html.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}
