package bookexport

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"strings"

	"ader/internal/book"
)

type markup struct {
	structure
	bytes.Buffer
	positions map[string]int
	mobi      bool
	links     []positionLink
}

type positionLink struct {
	start int
	id    string
}

func (m *markup) open(tag, id string, titlePage bool) {
	start := m.Len()
	m.WriteString("<" + tag)
	if target := m.ids[id]; target != "" {
		m.positions[target] = start
		m.WriteString(` id="` + target + `"`)
	}
	if titlePage && !m.mobi {
		m.WriteString(` epub:type="titlepage"`)
	}
	m.WriteString(">")
}

func (m *markup) blocks(ctx context.Context, blocks []book.Block) error {
	for i, b := range blocks {
		if id := m.chapterIDs[&blocks[i]]; id != "" {
			b.ID = id
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		tag := "p"
		switch b.Kind {
		case book.Section, book.TitlePage:
			tag = "section"
		case book.Heading:
			tag = "h3"
		case book.ChapterTitle:
			tag = "h1"
		case book.Quotation:
			tag = "blockquote"
		case book.List:
			tag = "ul"
			if len(b.Children) > 0 && b.Children[0].Kind == book.Definition {
				tag = "dl"
			}
		case book.ListItem:
			tag = "li"
		case book.Definition:
			tag = "dd"
			if i%2 == 0 {
				tag = "dt"
			}
		case book.Preformatted:
			tag = "pre"
		case book.Separator:
			if id := m.ids[b.ID]; id != "" {
				m.positions[id] = m.Len()
				m.WriteString(`<hr id="` + id + `"/>`)
			} else {
				m.WriteString("<hr/>")
			}
			continue
		}
		m.open(tag, b.ID, b.Kind == book.TitlePage)
		if b.Kind == book.ChapterTitle {
			for i, part := range b.Children {
				if i > 0 {
					m.WriteString("<br/>")
				}
				if part.ID != "" {
					m.open("span", part.ID, false)
					m.WriteString("</span>")
				}
				m.inlines(part.Inlines)
			}
		} else if err := m.blocks(ctx, b.Children); err != nil {
			return err
		}
		m.inlines(b.Inlines)
		m.WriteString("</" + tag + ">")
	}
	return nil
}

func (m *markup) inlines(runs []book.Inline) {
	script := ""
	for _, run := range runs {
		if run.ID != "" {
			m.open("span", run.ID, false)
			m.WriteString("</span>")
		}
		switch run.Kind {
		case book.LineBreak:
			m.WriteString("<br/>")
			continue
		case book.Superscript, book.Subscript:
			if script != "" {
				m.WriteString("</" + script + ">")
			}
			script = "sub"
			if run.Kind == book.Superscript {
				script = "sup"
			}
			m.WriteString("<" + script + ">")
			continue
		case book.ScriptEnd:
			if script != "" {
				m.WriteString("</" + script + ">")
				script = ""
			}
			continue
		}
		link := m.link(run.Link)
		if link != "" {
			if m.mobi && strings.HasPrefix(link, "#") {
				m.WriteString(`<a filepos="`)
				m.links = append(m.links, positionLink{start: m.Len(), id: link[1:]})
				m.WriteString(`0000000000">`)
			} else {
				m.WriteString(`<a href="` + html.EscapeString(link) + `">`)
			}
		}
		if run.Strong {
			m.WriteString("<strong>")
		}
		if run.Emphasis {
			m.WriteString("<em>")
		}
		if run.Quotation {
			m.WriteString("<q>")
		}
		text := html.EscapeString(run.Text)
		if image := m.images[run.ResourceID]; run.Kind == book.Image && image != "" {
			if m.mobi {
				fmt.Fprintf(m, `<img recindex="%d" alt="%s"/>`, m.imageIndex[run.ResourceID], text)
			} else {
				fmt.Fprintf(m, `<img src="%s" alt="%s"/>`, image, text)
			}
		} else {
			m.WriteString(text)
		}
		if run.Quotation {
			m.WriteString("</q>")
		}
		if run.Emphasis {
			m.WriteString("</em>")
		}
		if run.Strong {
			m.WriteString("</strong>")
		}
		if link != "" {
			m.WriteString("</a>")
		}
	}
	if script != "" {
		m.WriteString("</" + script + ">")
	}
}

func (s structure) navigation(entries []book.TOCEntry, prefix string) string {
	var nav strings.Builder
	nav.WriteString("<ol>")
	for _, entry := range entries {
		nav.WriteString("<li>")
		title := html.EscapeString(entry.Title)
		if id := s.ids[entry.TargetID]; id != "" {
			fmt.Fprintf(&nav, `<a href="%s#%s">%s</a>`, prefix, id, title)
		} else {
			nav.WriteString("<span>" + title + "</span>")
		}
		if len(entry.Children) > 0 {
			nav.WriteString(s.navigation(entry.Children, prefix))
		}
		nav.WriteString("</li>")
	}
	nav.WriteString("</ol>")
	return nav.String()
}
