package bookexport

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"ader/internal/book"
)

type FB2 struct{}

func (FB2) Format() Format {
	return Format{Name: "FB2", Suffix: ".fb2", Fields: []Field{Title, Author, Series, SeriesNumber}}
}

func (FB2) Validate(meta book.Metadata) error {
	if strings.TrimSpace(meta.Title) == "" {
		return errors.New("Enter a title")
	}
	if strings.TrimSpace(strings.Join(meta.Authors, "")) == "" {
		return errors.New("Enter an author")
	}
	if meta.SeriesNumber != nil && strings.Contains(meta.SeriesNumber.String(), ".") {
		return errors.New("FB2 requires an integer series number")
	}
	return nil
}

func (FB2ZIP) Write(ctx context.Context, out io.Writer, doc Document) error {
	name := strings.TrimSuffix(doc.Filename, ".zip")
	if name == "" {
		name = "Book.fb2"
	}
	if !strings.HasSuffix(name, ".fb2") || strings.ContainsAny(name, `/\:`) || name == ".fb2" {
		return errors.New("Invalid FB2 archive member")
	}
	z := zip.NewWriter(out)
	member, err := z.Create(name)
	if err != nil {
		return err
	}
	if err := (FB2{}).Write(ctx, member, doc); err != nil {
		return err
	}
	return z.Close()
}

type fb2Writer struct {
	structure
	ctx     context.Context
	encoder *xml.Encoder
	err     error
}

func (w *fb2Writer) token(token xml.Token) {
	if w.err == nil {
		w.err = w.encoder.EncodeToken(token)
	}
}

func (w *fb2Writer) start(tag string, attributes ...string) {
	element := xml.StartElement{Name: xml.Name{Local: tag}}
	for i := 0; i < len(attributes); i += 2 {
		if attributes[i+1] != "" {
			element.Attr = append(element.Attr, xml.Attr{Name: xml.Name{Local: attributes[i]}, Value: attributes[i+1]})
		}
	}
	w.token(element)
}

func (w *fb2Writer) end(tag string)         { w.token(xml.EndElement{Name: xml.Name{Local: tag}}) }
func (w *fb2Writer) text(text string)       { w.token(xml.CharData(text)) }
func (w *fb2Writer) field(tag, text string) { w.start(tag); w.text(text); w.end(tag) }

func (f FB2) Write(ctx context.Context, out io.Writer, doc Document) error {
	if err := f.Validate(doc.Metadata); err != nil {
		return err
	}
	if doc.Book == nil {
		return errors.New("Missing book")
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	if _, err := io.WriteString(out, xml.Header); err != nil {
		return err
	}
	w := fb2Writer{structure: indexBook(doc.Book), ctx: ctx, encoder: xml.NewEncoder(out)}
	blocks := w.prepareBlocks(doc.Book.Contents, false)
	w.start("FictionBook", "xmlns", "http://www.gribuser.ru/xml/fictionbook/2.0", "xmlns:l", "http://www.w3.org/1999/xlink")
	w.start("description")
	w.start("title-info")
	w.field("genre", "foreign_other")
	for _, author := range doc.Metadata.Authors {
		w.start("author")
		w.field("nickname", author)
		w.end("author")
	}
	w.field("book-title", doc.Metadata.Title)
	if cover := w.images[doc.Book.CoverID]; cover != "" {
		w.start("coverpage")
		w.start("image", "l:href", "#"+cover)
		w.end("image")
		w.end("coverpage")
	}
	w.field("lang", doc.Book.Language)
	if doc.Metadata.Series != "" {
		number := ""
		if doc.Metadata.SeriesNumber != nil {
			number = doc.Metadata.SeriesNumber.String()
		}
		w.start("sequence", "name", doc.Metadata.Series, "number", number)
		w.end("sequence")
	}
	w.end("title-info")
	w.start("document-info")
	w.start("author")
	w.field("nickname", "Ader")
	w.end("author")
	w.field("program-used", "Ader")
	w.field("date", time.Now().UTC().Format("2006-01-02"))
	w.field("id", fmt.Sprintf("%x", id))
	w.field("version", "1.0")
	w.end("document-info")
	w.end("description")
	w.start("body")
	if len(doc.Book.Contents) == 0 {
		return errors.New("Book has no content")
	}
	if len(blocks) > 1 && w.bodyImage(blocks[0]) {
		blocks = blocks[1:]
	}
	// The EPUB reader wraps each spine item in a section. A printed title
	// inside the first item belongs before the FB2 body sections.
	if blocks[0].Kind == book.Section && len(blocks[0].Children) > 0 && blocks[0].Children[0].Kind == book.TitlePage {
		first := blocks[0]
		w.title(first.Children[0])
		first.Children = first.Children[1:]
		blocks = blocks[1:]
		if len(first.Children) > 0 || first.ID != "" {
			blocks = append([]book.Block{first}, blocks...)
		}
	}
	if len(blocks) > 0 && blocks[0].Kind == book.TitlePage {
		w.title(blocks[0])
		blocks = blocks[1:]
	}
	for len(blocks) > 1 && blocks[0].Kind == book.Quotation {
		w.start("epigraph", "id", w.ids[blocks[0].ID])
		w.blocks(blocks[0].Children)
		w.end("epigraph")
		blocks = blocks[1:]
	}
	if len(blocks) == 0 {
		blocks = []book.Block{{Kind: book.Section}}
	}
	w.sections(blocks)
	w.end("body")
	for _, name := range w.resources {
		if err := ctx.Err(); err != nil {
			return err
		}
		res := doc.Book.Resources[name]
		w.start("binary", "id", w.images[name], "content-type", res.MediaType)
		w.text(base64.StdEncoding.EncodeToString(res.Data))
		w.end("binary")
	}
	w.end("FictionBook")
	if w.err != nil {
		return w.err
	}
	return w.encoder.Flush()
}

// A top-level FB2 image is a standalone image paragraph in the logical book.
// Use the body image slot so the following title still belongs to the book.
func (w *fb2Writer) bodyImage(block book.Block) bool {
	if block.Kind != book.Paragraph || len(block.Inlines) != 1 || len(block.Children) != 0 {
		return false
	}
	run := block.Inlines[0]
	image := w.images[run.ResourceID]
	if run.Kind != book.Image || image == "" || run.Link != "" {
		return false
	}
	w.start("image", "id", w.ids[block.ID], "l:href", "#"+image, "alt", run.Text)
	w.end("image")
	return true
}

func (w *fb2Writer) sections(blocks []book.Block) {
	// FB2 permits either child sections or paragraphs in a section.
	for len(blocks) > 0 {
		if w.err != nil {
			return
		}
		if err := w.ctx.Err(); err != nil {
			w.err = err
			return
		}
		if blocks[0].Kind == book.Section {
			block := blocks[0]
			w.start("section", "id", w.ids[block.ID])
			children := block.Children
			multipleChapters := false
			for _, child := range children[min(1, len(children)):] {
				if child.Kind == book.ChapterTitle {
					multipleChapters = true
					break
				}
			}
			if !multipleChapters && len(children) > 0 && (children[0].Kind == book.ChapterTitle || children[0].Kind == book.Heading) {
				w.title(children[0])
				children = children[1:]
			}
			nested := multipleChapters
			for _, child := range children {
				if child.Kind == book.Section {
					nested = true
					break
				}
			}
			if nested {
				w.sections(children)
			} else {
				w.sectionContent(children)
			}
			w.end("section")
			blocks = blocks[1:]
			continue
		}
		w.start("section")
		if blocks[0].Kind == book.ChapterTitle || blocks[0].Kind == book.TitlePage || blocks[0].Kind == book.Heading {
			w.title(blocks[0])
			blocks = blocks[1:]
		}
		n := 0
		for n < len(blocks) && blocks[n].Kind != book.Section && blocks[n].Kind != book.ChapterTitle {
			n++
		}
		w.sectionContent(blocks[:n])
		w.end("section")
		blocks = blocks[n:]
	}
}

func (w *fb2Writer) sectionContent(blocks []book.Block) {
	if len(blocks) == 0 {
		w.start("empty-line")
		w.end("empty-line")
		return
	}
	w.blocks(blocks)
}

func (w *fb2Writer) title(block book.Block) {
	w.start("title")
	for _, paragraph := range block.Children {
		w.paragraph("p", paragraph)
	}
	w.end("title")
}

func (w *fb2Writer) blocks(blocks []book.Block) {
	for _, block := range blocks {
		if w.err != nil {
			return
		}
		if err := w.ctx.Err(); err != nil {
			w.err = err
			return
		}
		switch block.Kind {
		case book.Separator:
			if block.ID != "" {
				w.paragraph("p", block)
			}
			w.start("empty-line")
			w.end("empty-line")
		case book.Heading, book.ChapterTitle, book.TitlePage:
			for _, line := range block.Children {
				w.paragraph("subtitle", line)
			}
		case book.Verse:
			w.start("poem")
			w.start("stanza")
			w.paragraph("v", block)
			w.end("stanza")
			w.end("poem")
		case book.Quotation:
			w.start("cite", "id", w.ids[block.ID])
			w.blocks(block.Children)
			w.end("cite")
		case book.Paragraph, book.Preformatted:
			w.paragraph("p", block)
		default:
			if block.ID != "" || len(block.Inlines) > 0 {
				w.paragraph("p", block)
			}
			w.blocks(block.Children)
		}
	}
}

func (w *fb2Writer) paragraph(tag string, block book.Block) {
	w.start(tag, "id", w.ids[block.ID])
	script := ""
	for _, run := range block.Inlines {
		switch run.Kind {
		case book.LineBreak:
			if script != "" {
				w.end(script)
			}
			w.end(tag)
			w.start(tag)
			if script != "" {
				w.start(script)
			}
		case book.Subscript, book.Superscript:
			if script != "" {
				w.end(script)
			}
			script = "sub"
			if run.Kind == book.Superscript {
				script = "sup"
			}
			w.start(script)
		case book.ScriptEnd:
			if script != "" {
				w.end(script)
				script = ""
			}
		default:
			link := w.link(run.Link)
			if link != "" {
				w.start("a", "l:href", link)
			}
			if run.Strong {
				w.start("strong")
			}
			if run.Emphasis {
				w.start("emphasis")
			}
			if image := w.images[run.ResourceID]; run.Kind == book.Image && image != "" {
				w.start("image", "l:href", "#"+image, "alt", run.Text)
				w.end("image")
			} else {
				w.text(run.Text)
			}
			if run.Emphasis {
				w.end("emphasis")
			}
			if run.Strong {
				w.end("strong")
			}
			if link != "" {
				w.end("a")
			}
		}
	}
	if script != "" {
		w.end(script)
	}
	w.end(tag)
}

// Prepare the emitted paragraphs before writing links. A title can contain
// several nested headings, while FB2 only permits paragraph IDs inside titles.
func (w *fb2Writer) prepareBlocks(blocks []book.Block, inQuote bool) []book.Block {
	prepared := make([]book.Block, 0, len(blocks))
	for _, block := range blocks {
		switch block.Kind {
		case book.TitlePage, book.ChapterTitle, book.Heading:
			block.Children = w.titleLines(block, nil, "")
			if inQuote {
				// Epigraphs may contain paragraphs, but not subtitle elements.
				prepared = append(prepared, block.Children...)
				continue
			}
			block.Inlines = nil
			block.ID = ""
		default:
			block = w.prepareParagraph(block)
			block.Children = w.prepareBlocks(block.Children, inQuote || block.Kind == book.Quotation)
		}
		// FB2 cites cannot contain another cite. Keep the inner text in place
		// and attach the quotation's target to its first paragraph when free.
		if inQuote && block.Kind == book.Quotation {
			if block.ID != "" && len(block.Children) > 0 && block.Children[0].Kind == book.Paragraph && block.Children[0].ID == "" {
				block.Children[0].ID = block.ID
				block.ID = ""
			}
			if block.ID != "" || len(block.Inlines) > 0 {
				prepared = append(prepared, book.Block{ID: block.ID, Inlines: block.Inlines})
			}
			prepared = append(prepared, block.Children...)
			continue
		}
		prepared = append(prepared, block)
	}
	return prepared
}

// A title's own ID and a nested anchor in its first paragraph name the same
// destination. Later title lines retain their own targets.
func (w *fb2Writer) titleLines(block book.Block, lines []book.Block, inherited string) []book.Block {
	if inherited != "" {
		if block.ID != "" {
			w.ids[block.ID] = w.ids[inherited]
		}
		block.ID = inherited
	}
	if len(block.Inlines) > 0 || len(block.Children) == 0 {
		line := book.Block{ID: block.ID, Inlines: block.Inlines}
		lines = append(lines, w.prepareParagraph(line))
		block.ID = ""
	}
	for _, child := range block.Children {
		lines = w.titleLines(child, lines, block.ID)
		block.ID = ""
	}
	return lines
}

func (w *fb2Writer) prepareParagraph(block book.Block) book.Block {
	for _, run := range block.Inlines {
		if run.ID == "" {
			continue
		}
		if block.ID == "" {
			block.ID = run.ID
		}
		w.ids[run.ID] = w.ids[block.ID]
	}
	return block
}
