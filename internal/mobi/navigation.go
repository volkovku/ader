package mobi

import (
	"bytes"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/bookhtml"

	"golang.org/x/net/html"
)

func positionID(offset int) string { return "mobi:pos:" + strconv.Itoa(offset) }

var entity = regexp.MustCompile(`&(?:[a-zA-Z][a-zA-Z0-9]*|#(?:[xX][0-9a-fA-F]+|[0-9]+));?`)

func link(node *html.Node) string {
	if pos, err := strconv.ParseUint(bookhtml.Attr(node, "filepos"), 10, 32); err == nil {
		return "#" + positionID(int(pos))
	}
	href := strings.TrimSpace(bookhtml.Attr(node, "href"))
	if strings.HasPrefix(href, "#") {
		if id, err := url.PathUnescape(href[1:]); err == nil {
			return "#" + id
		}
	}
	return href
}

// File positions count bytes in the original uncompressed markup. Collect the
// requested offsets before converting Windows-1252 or expanding HTML entities.
func positions(data string, ncx []book.TOCEntry) []int {
	requested := make(map[int]bool)
	add := func(id string) {
		value, ok := strings.CutPrefix(id, "mobi:pos:")
		if !ok {
			return
		}
		if offset, err := strconv.Atoi(value); err == nil && offset >= 0 && offset < len(data) {
			requested[offset] = true
		}
	}
	var visit func([]book.TOCEntry)
	visit = func(entries []book.TOCEntry) {
		for _, entry := range entries {
			add(entry.TargetID)
			visit(entry.Children)
		}
	}
	visit(ncx)
	z := html.NewTokenizer(strings.NewReader(data))
	for kind := z.Next(); kind != html.ErrorToken; kind = z.Next() {
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		name, _ := z.TagName()
		if string(name) != "a" && string(name) != "reference" {
			continue
		}
		for {
			key, value, more := z.TagAttr()
			if string(key) == "filepos" {
				add("mobi:pos:" + string(value))
			}
			if !more {
				break
			}
		}
	}
	offsets := make([]int, 0, len(requested))
	for n := range requested {
		offsets = append(offsets, n)
	}
	slices.Sort(offsets)
	return offsets
}

func (db *database) parseHTML(data string, ncx []book.TOCEntry) (*html.Node, error) {
	offsets := positions(data, ncx)
	z := html.NewTokenizer(strings.NewReader(data))
	var out bytes.Buffer
	start := 0
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			if z.Err() != io.EOF {
				return nil, z.Err()
			}
			break
		}
		raw := z.Raw()
		end := start + len(raw)
		// Inserting markup in a character reference would change the text.
		var reference []int
		base := start
		if kind == html.TextToken && len(offsets) > 0 && offsets[0] < end {
			reference = entity.FindStringIndex(data[base:end])
		}
		for len(offsets) > 0 && offsets[0] < end {
			pos := offsets[0]
			offsets = offsets[1:]
			if pos != start && (kind != html.TextToken || db.encoding == 65001 && !utf8.RuneStart(data[pos])) {
				continue
			}
			for reference != nil && base+reference[1] <= pos {
				base += reference[1]
				reference = entity.FindStringIndex(data[base:end])
			}
			if reference != nil && pos > base+reference[0] && pos < base+reference[1] {
				continue
			}
			out.WriteString(data[start:pos])
			out.WriteString(`<span id="` + positionID(pos) + `"></span>`)
			start = pos
		}
		out.WriteString(data[start:end])
		start = end
		if kind == html.StartTagToken || kind == html.SelfClosingTagToken {
			name, _ := z.TagName()
			// HTML treats unknown tags as containers. Close page breaks explicitly.
			if string(name) == "mbp:pagebreak" {
				out.WriteString("</mbp:pagebreak>")
			}
		}
	}
	decoded, err := db.decode(out.Bytes())
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(strings.NewReader(decoded))
	if err != nil {
		return nil, err
	}
	hideInlineStyles(doc)
	return doc, nil
}

// Map MOBI inline display declarations to the shared hidden-element rule.
func hideInlineStyles(node *html.Node) {
	if node.Type == html.ElementNode {
		var display string
		for _, decl := range strings.Split(bookhtml.Attr(node, "style"), ";") {
			key, value, ok := strings.Cut(decl, ":")
			if ok && strings.EqualFold(strings.TrimSpace(key), "display") {
				value, _, _ = strings.Cut(value, "!")
				display = strings.TrimSpace(value)
			}
		}
		if strings.EqualFold(display, "none") {
			node.Attr = append(node.Attr, html.Attribute{Key: "hidden"})
			return
		}
	}
	for c := node.FirstChild; c != nil; c = c.NextSibling {
		hideInlineStyles(c)
	}
}

func htmlContents(doc *html.Node) []book.TOCEntry {
	var toc string
	var nav, section *html.Node
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "reference":
				if strings.EqualFold(bookhtml.Attr(n, "type"), "toc") {
					toc = strings.TrimPrefix(link(n), "#")
				}
			case "nav":
				if bookhtml.HasWord(bookhtml.Attr(n, "role"), "doc-toc") || bookhtml.HasWord(bookhtml.Attr(n, "epub:type"), "toc") {
					nav = n
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(doc)
	if nav != nil {
		return navEntries(nav)
	}
	if toc == "" {
		return nil
	}
	var locate func(*html.Node)
	locate = func(n *html.Node) {
		if bookhtml.Attr(n, "id") == toc || n.Data == "a" && bookhtml.Attr(n, "name") == toc {
			section = n
			return
		}
		for c := n.FirstChild; c != nil && section == nil; c = c.NextSibling {
			locate(c)
		}
	}
	locate(doc)
	if section == nil {
		return nil
	}
	// A guide can point to the page break immediately before the list.
	if (section.Data == "a" || section.Data == "span") && section.FirstChild == nil {
		section = section.NextSibling
	}
	for section != nil && (section.Data == "mbp:pagebreak" || section.Type == html.CommentNode || section.Type == html.TextNode && strings.TrimSpace(section.Data) == "") {
		section = section.NextSibling
	}
	if section == nil {
		return nil
	}
	// A container of links is one list even when the rows use different
	// wrappers or line breaks. Inspect mixed containers one row at a time.
	if section.Data == "div" || section.Data == "section" {
		if !containsProse(section) {
			entries := navEntries(section)
			targets := make(map[string]bool)
			addTargets(targets, entries)
			if len(entries) > 0 && !containsTarget(section, targets) {
				section.Attr = append(section.Attr, html.Attribute{Key: "hidden"})
				return entries
			}
		}
		section = section.FirstChild
	}
	// A guide filepos can point to the first of several linked paragraphs.
	var entries []book.TOCEntry
	targets := make(map[string]bool)
	for node := section; node != nil; node = node.NextSibling {
		if node.Type == html.TextNode && strings.TrimSpace(node.Data) != "" {
			break
		}
		if node.Type != html.ElementNode {
			continue
		}
		if node.Data == "mbp:pagebreak" || containsTarget(node, targets) {
			break
		}
		if node.Data == "br" {
			node.Attr = append(node.Attr, html.Attribute{Key: "hidden"})
			continue
		}
		list := navEntries(node)
		if len(list) == 0 && len(entries) > 0 || len(list) > 0 && containsProse(node) {
			break
		}
		if len(list) > 0 {
			node.Attr = append(node.Attr, html.Attribute{Key: "hidden"})
			addTargets(targets, list)
		}
		entries = append(entries, list...)
		if node.Data == "ol" || node.Data == "ul" {
			break
		}
	}
	return entries
}

func addTargets(targets map[string]bool, entries []book.TOCEntry) {
	for _, entry := range entries {
		targets[entry.TargetID] = true
		addTargets(targets, entry.Children)
	}
}

func containsTarget(node *html.Node, targets map[string]bool) bool {
	if targets[bookhtml.Attr(node, "id")] || node.Data == "a" && targets[bookhtml.Attr(node, "name")] {
		return true
	}
	for c := node.FirstChild; c != nil; c = c.NextSibling {
		if containsTarget(c, targets) {
			return true
		}
	}
	return false
}

var listNumber = regexp.MustCompile(`^[0-9]+[.)]$`)

func containsProse(node *html.Node) bool {
	if node.Data == "a" || bookhtml.SkipContent(node) {
		return false
	}
	if node.Type == html.TextNode {
		text := strings.TrimSpace(node.Data)
		return text != "" && !(node.Parent != nil && node.Parent.Data == "li" && listNumber.MatchString(text))
	}
	for c := node.FirstChild; c != nil; c = c.NextSibling {
		if containsProse(c) {
			return true
		}
	}
	return false
}

func navEntries(node *html.Node) []book.TOCEntry {
	var entries []book.TOCEntry
	if node.Data == "a" {
		href := link(node)
		if !strings.HasPrefix(href, "#") {
			return nil
		}
		var label strings.Builder
		var visit func(*html.Node)
		visit = func(n *html.Node) {
			if n.Type == html.TextNode {
				label.WriteString(n.Data)
			}
			if n.Data == "img" {
				label.WriteString(bookhtml.Attr(n, "alt"))
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				visit(c)
			}
		}
		visit(node)
		title := strings.Join(strings.Fields(label.String()), " ")
		if title != "" {
			return []book.TOCEntry{{Title: title, TargetID: href[1:]}}
		}
		return nil
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode {
			continue
		}
		list := navEntries(child)
		if node.Data == "li" && (child.Data == "ol" || child.Data == "ul") && len(entries) > 0 {
			entries[len(entries)-1].Children = list
		} else {
			entries = append(entries, list...)
		}
	}
	return entries
}

func resolveTOC(blocks []book.Block, ncx, contents []book.TOCEntry) []book.TOCEntry {
	targets := make(map[string]bool)
	var collect func([]book.Block)
	collect = func(blocks []book.Block) {
		for i := range blocks {
			block := &blocks[i]
			if block.ID != "" {
				targets[block.ID] = true
			}
			for _, run := range block.Inlines {
				if run.ID != "" {
					targets[run.ID] = true
				}
			}
			carryAnchors(block)
			collect(block.Children)
		}
	}
	collect(blocks)
	var filter func([]book.TOCEntry) []book.TOCEntry
	filter = func(entries []book.TOCEntry) []book.TOCEntry {
		var resolved []book.TOCEntry
		for _, entry := range entries {
			entry.Children = filter(entry.Children)
			if !targets[entry.TargetID] {
				entry.TargetID = ""
			}
			if entry.Title != "" && entry.TargetID != "" || len(entry.Children) > 0 {
				resolved = append(resolved, entry)
			}
		}
		return resolved
	}
	toc := filter(ncx)
	if len(toc) == 0 {
		toc = filter(contents)
	}
	chapters := make(map[string]bool)
	var add func([]book.TOCEntry)
	add = func(entries []book.TOCEntry) {
		for _, entry := range entries {
			if entry.TargetID != "" {
				chapters[entry.TargetID] = true
			}
			add(entry.Children)
		}
	}
	add(toc)
	if len(chapters) > 0 {
		splitChapterLines(blocks, chapters)
	}
	return toc
}

// Empty sections pass their targets to the next reader line, even when the
// source anchor is surrounded by indentation between HTML elements.
func carryAnchors(block *book.Block) {
	if block.Kind != book.Paragraph {
		return
	}
	for _, run := range block.Inlines {
		if run.Kind != book.Text || strings.TrimSpace(run.Text) != "" {
			return
		}
	}
	for _, run := range block.Inlines {
		if run.ID != "" {
			block.Children = append(block.Children, book.Block{Kind: book.Section, ID: run.ID})
		}
	}
	if len(block.Children) > 0 {
		block.Kind = book.Section
		block.Inlines = nil
	}
}

// Chapters and their previews address source lines. Start a new line at an
// inline chapter target only after preceding visible text on the same line.
func splitChapterLines(blocks []book.Block, chapters map[string]bool) {
	for i := range blocks {
		block := &blocks[i]
		splitChapterLines(block.Children, chapters)
		var runs []book.Inline
		visible := false
		for j, run := range block.Inlines {
			if visible && chapters[run.ID] {
				if runs == nil {
					runs = append(runs, block.Inlines[:j]...)
				}
				runs = append(runs, book.Inline{Kind: book.LineBreak})
				visible = false
			}
			if runs != nil {
				runs = append(runs, run)
			}
			if run.Kind == book.LineBreak {
				visible = false
			}
			if run.Kind == book.Image || strings.TrimSpace(run.Text) != "" {
				visible = true
			}
		}
		if runs != nil {
			block.Inlines = runs
		}
	}
}
