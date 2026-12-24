package fb2

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	"ader/internal/book"

	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

type author struct {
	First    string `xml:"first-name"`
	Middle   string `xml:"middle-name"`
	Last     string `xml:"last-name"`
	Nickname string `xml:"nickname"`
}

type body []book.Block

func (b *body) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	blocks, err := readBlocks(d, start.Name.Local, book.Paragraph, 0)
	*b = blocks
	return err
}

func newDecoder(input io.Reader) *xml.Decoder {
	r := bufio.NewReader(input)
	prefix, _ := r.Peek(2)
	utf16 := bytes.Equal(prefix, []byte{0xff, 0xfe}) || bytes.Equal(prefix, []byte{0xfe, 0xff})
	d := xml.NewDecoder(transform.NewReader(r, unicode.BOMOverride(transform.Nop)))
	d.CharsetReader = func(label string, in io.Reader) (io.Reader, error) {
		if utf16 && strings.HasPrefix(strings.ToLower(label), "utf-16") {
			return in, nil
		}
		enc, err := htmlindex.Get(label)
		if err != nil {
			return nil, err
		}
		return enc.NewDecoder().Reader(in), nil
	}
	return d
}

func decode(input io.Reader) (*book.Book, error) {
	d := newDecoder(input)
	var doc struct {
		XMLName   xml.Name   `xml:"FictionBook"`
		Title     string     `xml:"description>title-info>book-title"`
		Authors   []author   `xml:"description>title-info>author"`
		Sequences []sequence `xml:"description>title-info>sequence"`
		Language  string     `xml:"description>title-info>lang"`
		Cover     struct {
			Href string `xml:"href,attr"`
		} `xml:"description>title-info>coverpage>image"`
		Bodies   []body `xml:"body"`
		Binaries []struct {
			ID   string `xml:"id,attr"`
			Type string `xml:"content-type,attr"`
			Data string `xml:",chardata"`
		} `xml:"binary"`
	}
	if err := d.Decode(&doc); err != nil {
		return nil, err
	}
	// Consume the ZIP member through EOF to verify its checksum.
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch value := tok.(type) {
		case xml.StartElement:
			return nil, fmt.Errorf("unexpected element after FictionBook")
		case xml.CharData:
			if len(bytes.TrimSpace(value)) != 0 {
				return nil, fmt.Errorf("unexpected text after FictionBook")
			}
		}
	}
	if len(doc.Bodies) == 0 {
		return nil, fmt.Errorf("FB2 document has no body")
	}
	b := &book.Book{Title: strings.TrimSpace(doc.Title), Language: strings.TrimSpace(doc.Language), CoverID: strings.TrimPrefix(doc.Cover.Href, "#")}
	b.Authors = authorNames(doc.Authors)
	var metadata book.Metadata
	for _, seq := range doc.Sequences {
		seq.apply(&metadata)
		if metadata.SeriesNumber != nil {
			break
		}
	}
	b.Series, b.SeriesNumber = metadata.Series, metadata.SeriesNumber
	for i, blocks := range doc.Bodies {
		if i > 0 {
			for j := range blocks {
				if blocks[j].Kind == book.TitlePage {
					blocks[j].Kind = book.Section
				}
			}
		}
		b.Contents = append(b.Contents, blocks...)
	}
	b.Resources = make(map[string]book.Resource, len(doc.Binaries))
	for _, bin := range doc.Binaries {
		data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(bin.Data), ""))
		if err != nil {
			return nil, fmt.Errorf("binary %q: %w", bin.ID, err)
		}
		b.Resources[bin.ID] = book.Resource{MediaType: bin.Type, Data: data}
	}
	return b, nil
}

func authorNames(authors []author) []string {
	var names []string
	for _, a := range authors {
		name := strings.Join(strings.Fields(a.First+" "+a.Middle+" "+a.Last), " ")
		if name == "" {
			name = strings.TrimSpace(a.Nickname)
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

func attr(start xml.StartElement, name string) string {
	for _, a := range start.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func readBlocks(d *xml.Decoder, parent string, kind book.BlockKind, depth int) ([]book.Block, error) {
	if depth > 256 {
		return nil, fmt.Errorf("FB2 nesting is too deep")
	}
	var blocks []book.Block
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, err
		}
		switch s := tok.(type) {
		case xml.EndElement:
			return blocks, nil
		case xml.StartElement:
			b := book.Block{ID: attr(s, "id"), Kind: kind}
			switch s.Name.Local {
			case "p", "subtitle", "v", "text-author", "date", "td", "th":
				if s.Name.Local == "subtitle" {
					b.Kind = book.Heading
				} else if s.Name.Local == "v" {
					b.Kind = book.Verse
				}
				b.Inlines, err = readInlines(d, book.Inline{}, depth+1)
			case "empty-line", "image":
				if s.Name.Local == "image" {
					b.Inlines = []book.Inline{imageInline(s)}
				}
				err = d.Skip()
			default:
				childKind := kind
				b.Kind = book.Section
				switch s.Name.Local {
				case "title":
					childKind = book.Heading
					if parent == "section" {
						b.Kind = book.ChapterTitle
					} else if parent == "body" {
						b.Kind = book.TitlePage
					}
				case "cite", "epigraph":
					b.Kind = book.Quotation
				}
				b.Children, err = readBlocks(d, s.Name.Local, childKind, depth+1)
			}
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, b)
		}
	}
}

func imageInline(s xml.StartElement) book.Inline {
	return book.Inline{Kind: book.Image, Text: attr(s, "alt"), ResourceID: strings.TrimPrefix(attr(s, "href"), "#")}
}

func readInlines(d *xml.Decoder, style book.Inline, depth int) ([]book.Inline, error) {
	if depth > 256 {
		return nil, fmt.Errorf("FB2 nesting is too deep")
	}
	var runs []book.Inline
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, err
		}
		switch s := tok.(type) {
		case xml.EndElement:
			return runs, nil
		case xml.CharData:
			run := style
			run.Text = string(s)
			runs = append(runs, run)
		case xml.StartElement:
			next := style
			switch s.Name.Local {
			case "image":
				run := imageInline(s)
				run.Link = style.Link
				runs = append(runs, run)
				if err := d.Skip(); err != nil {
					return nil, err
				}
				continue
			case "strong":
				next.Strong = true
			case "emphasis":
				next.Emphasis = true
			case "a":
				next.Link = attr(s, "href")
			}
			children, err := readInlines(d, next, depth+1)
			if err != nil {
				return nil, err
			}
			if len(children) > 0 && attr(s, "id") != "" {
				children[0].ID = attr(s, "id")
			}
			if (s.Name.Local == "sup" || s.Name.Local == "sub") && book.HasScriptContent(children) {
				marker := style
				marker.Kind = book.Superscript
				if s.Name.Local == "sub" {
					marker.Kind = book.Subscript
				}
				runs = append(runs, marker)
				runs = append(runs, children...)
				marker.Kind = book.ScriptEnd
				runs = append(runs, marker)
				continue
			}
			runs = append(runs, children...)
		}
	}
}
