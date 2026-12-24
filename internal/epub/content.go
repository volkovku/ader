package epub

import (
	"ader/internal/book"
	"ader/internal/bookhtml"

	"golang.org/x/net/html"
)

type contentReader struct {
	member string
	images map[string]bool
	titles map[string]string
}

func (r contentReader) blocks(node *html.Node, style book.Inline) []book.Block {
	reader := bookhtml.Reader{
		Titles: r.titles,
		ID:     func(id string) string { return targetID(r.member, id) },
		Image: func(node *html.Node) string {
			href := attr(node, "src")
			if href == "" {
				href = attr(node, "href")
			}
			member, _, ok := resolveReference(r.member, href)
			if ok {
				r.images[member] = true
			}
			return member
		},
		Link: func(node *html.Node) string {
			href := attr(node, "href")
			if member, fragment, ok := resolveReference(r.member, href); ok {
				return "#" + targetID(member, fragment)
			}
			return href
		},
	}
	return reader.Blocks(node, style)
}

func (r contentReader) nodeID(node *html.Node) string {
	id := attr(node, "id")
	if id == "" {
		return ""
	}
	return targetID(r.member, id)
}

func attr(node *html.Node, key string) string              { return bookhtml.Attr(node, key) }
func hasWord(text, word string) bool                       { return bookhtml.HasWord(text, word) }
func firstElement(node *html.Node, name string) *html.Node { return bookhtml.FirstElement(node, name) }
func containerKind(node *html.Node) book.BlockKind         { return bookhtml.ContainerKind(node) }
func formatChapterTitle(blocks []book.Block, title string) []book.Block {
	return bookhtml.FormatChapterTitle(blocks, title)
}
