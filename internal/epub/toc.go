package epub

import (
	"strings"

	"ader/internal/book"

	"golang.org/x/net/html"
)

func (p *publication) readTOC(nav, ncx string) []book.TOCEntry {
	if nav != "" {
		if doc, err := p.readHTML(nav); err == nil {
			if list := navigationList(doc); list != nil {
				if entries := navEntries(nav, list); len(entries) != 0 {
					return entries
				}
			}
		}
	}
	if ncx != "" {
		var doc struct {
			Points []navPoint `xml:"navMap>navPoint"`
		}
		if err := p.readXML(ncx, &doc); err == nil {
			return ncxEntries(ncx, doc.Points)
		}
	}
	return nil
}

func navigationList(node *html.Node) *html.Node {
	if node.Type == html.ElementNode && node.Data == "nav" &&
		(hasWord(attr(node, "epub:type"), "toc") || hasWord(attr(node, "role"), "doc-toc")) {
		return firstElement(node, "ol")
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if list := navigationList(child); list != nil {
			return list
		}
	}
	return nil
}

func navEntries(member string, list *html.Node) []book.TOCEntry {
	var entries []book.TOCEntry
	for item := list.FirstChild; item != nil; item = item.NextSibling {
		if item.Type != html.ElementNode || item.Data != "li" {
			continue
		}
		var entry book.TOCEntry
		for child := item.FirstChild; child != nil; child = child.NextSibling {
			switch child.Data {
			case "a", "span":
				var label strings.Builder
				navLabel(child, &label)
				entry.Title = normalText(label.String())
				entry.TargetID = tocTarget(member, attr(child, "href"))
			case "ol":
				entry.Children = navEntries(member, child)
			}
		}
		if entry.Title != "" || len(entry.Children) > 0 {
			entries = append(entries, entry)
		}
	}
	return entries
}

func navLabel(node *html.Node, label *strings.Builder) {
	switch {
	case node.Type == html.TextNode:
		label.WriteString(node.Data)
	case node.Type == html.ElementNode && node.Data == "img":
		label.WriteString(attr(node, "alt"))
	default:
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			navLabel(child, label)
		}
	}
}

type navPoint struct {
	Label   string `xml:"navLabel>text"`
	Content struct {
		Source string `xml:"src,attr"`
	} `xml:"content"`
	Children []navPoint `xml:"navPoint"`
}

func ncxEntries(member string, points []navPoint) []book.TOCEntry {
	entries := make([]book.TOCEntry, 0, len(points))
	for _, point := range points {
		entries = append(entries, book.TOCEntry{
			Title: normalText(point.Label), TargetID: tocTarget(member, point.Content.Source),
			Children: ncxEntries(member, point.Children),
		})
	}
	return entries
}

func tocTarget(member, href string) string {
	if file, fragment, ok := resolveReference(member, href); ok {
		return targetID(file, fragment)
	}
	return ""
}

func tocTitles(entries []book.TOCEntry) map[string]string {
	titles := make(map[string]string)
	var visit func([]book.TOCEntry)
	visit = func(entries []book.TOCEntry) {
		for _, entry := range entries {
			if entry.Title != "" && entry.TargetID != "" && titles[entry.TargetID] == "" {
				titles[entry.TargetID] = entry.Title
			}
			visit(entry.Children)
		}
	}
	visit(entries)
	return titles
}
