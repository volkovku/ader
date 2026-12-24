package bookexport

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"html"
	"io"
	"strings"
	"time"

	"ader/internal/book"
)

func (e EPUB) Write(ctx context.Context, out io.Writer, doc Document) error {
	if doc.Book == nil || len(doc.Book.Contents) == 0 {
		return errors.New("Book has no content")
	}
	if err := e.Validate(doc.Metadata); err != nil {
		return err
	}
	s := indexBook(doc.Book)
	lang := doc.Book.Language
	if lang == "" {
		lang = "und"
	}
	title := html.EscapeString(doc.Metadata.Title)
	lang = html.EscapeString(lang)
	head := `<?xml version="1.0" encoding="UTF-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="` + lang + `"><head><title>` + title + `</title></head><body>`
	m := markup{structure: s, positions: make(map[string]int)}
	m.WriteString(head)
	if err := m.blocks(ctx, doc.Book.Contents); err != nil {
		return err
	}
	m.WriteString("</body></html>")
	toc := doc.Book.TOC
	if len(toc) == 0 {
		toc = s.chapters
	}
	nav := s.navigation(toc, "book.xhtml")
	if len(toc) == 0 {
		nav = `<ol><li><a href="book.xhtml">` + title + `</a></li></ol>`
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	var pkg strings.Builder
	pkg.WriteString(`<?xml version="1.0" encoding="UTF-8"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">`)
	fmt.Fprintf(&pkg, `<dc:identifier id="id">urn:uuid:%x-%x-%x-%x-%x</dc:identifier>`, id[:4], id[4:6], id[6:8], id[8:10], id[10:])
	fmt.Fprintf(&pkg, `<dc:title>%s</dc:title><dc:language>%s</dc:language>`, title, lang)
	for _, author := range doc.Metadata.Authors {
		pkg.WriteString("<dc:creator>" + html.EscapeString(author) + "</dc:creator>")
	}
	fmt.Fprintf(&pkg, `<meta property="dcterms:modified">%s</meta>`, time.Now().UTC().Format("2006-01-02T15:04:05Z"))
	if doc.Metadata.Series != "" {
		fmt.Fprintf(&pkg, `<meta property="belongs-to-collection" id="series">%s</meta><meta property="collection-type" refines="#series">series</meta>`, html.EscapeString(doc.Metadata.Series))
		if number := doc.Metadata.SeriesNumber; number != nil {
			fmt.Fprintf(&pkg, `<meta property="group-position" refines="#series">%s</meta>`, number.String())
		}
	}
	pkg.WriteString(`</metadata><manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="text" href="book.xhtml" media-type="application/xhtml+xml"/>`)
	for i, name := range s.resources {
		props := ""
		if name == doc.Book.CoverID {
			props = ` properties="cover-image"`
		}
		fmt.Fprintf(&pkg, `<item id="img%d" href="%s" media-type="%s"%s/>`, i, s.images[name], doc.Book.Resources[name].MediaType, props)
	}
	pkg.WriteString(`</manifest><spine><itemref idref="text"/></spine></package>`)
	z := zip.NewWriter(out)
	write := func(name string, method uint16, data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		writer, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			return err
		}
		_, err = writer.Write(data)
		return err
	}
	if err := write("mimetype", zip.Store, []byte("application/epub+zip")); err != nil {
		return err
	}
	for _, entry := range []struct{ name, content string }{
		{"META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
		{"book.opf", pkg.String()},
		{"nav.xhtml", head + `<nav epub:type="toc">` + nav + "</nav></body></html>"},
		{"book.xhtml", m.String()},
	} {
		if err := write(entry.name, zip.Deflate, []byte(entry.content)); err != nil {
			return err
		}
	}
	for _, name := range s.resources {
		if err := write(s.images[name], zip.Store, doc.Book.Resources[name].Data); err != nil {
			return err
		}
	}
	return z.Close()
}

func (EPUB) Validate(meta book.Metadata) error {
	if strings.TrimSpace(meta.Title) == "" {
		return errors.New("Enter a title")
	}
	if n := meta.SeriesNumber; n != nil && (meta.Series == "" || book.ParseSeriesNumber(n.String(), true) == nil) {
		return errors.New("Enter a series and valid EPUB position")
	}
	return nil
}
