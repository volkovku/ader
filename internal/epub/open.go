// Package epub imports textual EPUB 2 and EPUB 3 publications.
package epub

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"

	"ader/internal/book"

	"golang.org/x/net/html"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

type manifestItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MediaType  string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
	Fallback   string `xml:"fallback,attr"`
}

type packageDocument struct {
	XMLName  xml.Name `xml:"package"`
	Metadata struct {
		displayMetadata
		Languages []string `xml:"language"`
	} `xml:"metadata"`
	Items []manifestItem `xml:"manifest>item"`
	Spine struct {
		TOC   string `xml:"toc,attr"`
		Items []struct {
			ID     string `xml:"idref,attr"`
			Linear string `xml:"linear,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

type publication struct {
	archive   *zip.ReadCloser
	files     map[string]*zip.File
	encrypted map[string]bool
}

// Open reads an EPUB archive directly from its ZIP members.
func Open(filename string) (*book.Book, error) {
	p, err := openPublication(filename)
	if err != nil {
		return nil, err
	}
	defer p.archive.Close()
	return p.readBook()
}

func OpenReader(in io.ReaderAt, size int64) (*book.Book, error) {
	z, err := zip.NewReader(in, size)
	if err != nil {
		return nil, err
	}
	p, err := newPublication(z.File)
	if err != nil {
		return nil, err
	}
	return p.readBook()
}

func newPublication(files []*zip.File) (*publication, error) {
	p := &publication{files: make(map[string]*zip.File, len(files))}
	for _, file := range files {
		if file.FileInfo().IsDir() {
			continue
		}
		if p.files[file.Name] != nil {
			return nil, fmt.Errorf("EPUB contains duplicate entry %q", file.Name)
		}
		p.files[file.Name] = file
	}
	return p, nil
}

func openPublication(filename string) (*publication, error) {
	z, err := zip.OpenReader(filename)
	if err != nil {
		if z != nil {
			z.Close()
		}
		return nil, err
	}
	p, err := newPublication(z.File)
	if err != nil {
		z.Close()
		return nil, err
	}
	p.archive = z
	return p, nil
}

func (p *publication) packageMember() (string, error) {
	var container struct {
		XMLName xml.Name `xml:"container"`
		Roots   []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := p.readXML("META-INF/container.xml", &container); err != nil {
		return "", err
	}
	if len(container.Roots) == 0 {
		return "", fmt.Errorf("EPUB container has no package document")
	}
	opf, _, ok := resolveReference("", container.Roots[0].Path)
	if !ok {
		return "", fmt.Errorf("invalid EPUB package path %q", container.Roots[0].Path)
	}
	return opf, nil
}

func (p *publication) readBook() (*book.Book, error) {
	opf, err := p.packageMember()
	if err != nil {
		return nil, err
	}
	if err := p.readEncryption(); err != nil {
		return nil, err
	}
	var pkg packageDocument
	if err := p.readXML(opf, &pkg); err != nil {
		return nil, err
	}

	metadata := pkg.Metadata.bookMetadata()
	b := &book.Book{
		Title: metadata.Title, Authors: metadata.Authors, Language: firstText(pkg.Metadata.Languages),
		Resources: make(map[string]book.Resource),
	}
	items := make(map[string]manifestItem, len(pkg.Items))
	mediaTypes := make(map[string]string, len(pkg.Items))
	var nav, ncx string
	for _, item := range pkg.Items {
		items[item.ID] = item
		if member, _, ok := resolveReference(opf, item.Href); ok {
			mediaTypes[member] = item.MediaType
			if hasWord(item.Properties, "nav") {
				nav = member
			}
			if item.MediaType == "application/x-dtbncx+xml" && ncx == "" {
				ncx = member
			}
			if hasWord(item.Properties, "cover-image") {
				b.CoverID = member
			}
		}
	}
	if item, exists := items[pkg.Spine.TOC]; exists {
		ncx, _, _ = resolveReference(opf, item.Href)
	}
	for _, meta := range pkg.Metadata.Properties {
		if b.CoverID == "" && meta.Name == "cover" {
			b.CoverID, _, _ = resolveReference(opf, items[meta.Content].Href)
		}
	}
	b.TOC = p.readTOC(nav, ncx)
	titles := tocTitles(b.TOC)
	images := make(map[string]bool)
	for _, ref := range pkg.Spine.Items {
		if ref.Linear == "no" {
			continue
		}
		item, err := spineDocument(items, ref.ID)
		if err != nil {
			return nil, err
		}
		member, _, ok := resolveReference(opf, item.Href)
		if !ok {
			return nil, fmt.Errorf("EPUB spine item %q has unsupported location %q", ref.ID, item.Href)
		}
		doc, err := p.readHTML(member)
		if err != nil {
			return nil, err
		}
		body := firstElement(doc, "body")
		if body != nil {
			reader := contentReader{member: member, images: images, titles: titles}
			blocks := reader.blocks(body, book.Inline{})
			if len(blocks) != 0 {
				if id, kind := reader.nodeID(body), containerKind(body); id != "" || kind != book.Section {
					blocks = []book.Block{{Kind: kind, ID: id, Children: blocks}}
				}
				blocks = formatChapterTitle(blocks, titles[targetID(member, "")])
				b.Contents = append(b.Contents, book.Block{Kind: book.Section, ID: targetID(member, ""), Children: blocks})
			}
		}
	}
	if len(b.Contents) == 0 {
		return nil, fmt.Errorf("EPUB spine has no readable content")
	}
	if b.CoverID != "" {
		images[b.CoverID] = true
	}
	for member := range images {
		if p.files[member] == nil || p.encrypted[member] {
			continue
		}
		in, err := p.openMember(member)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(in)
		in.Close()
		if err != nil {
			return nil, fmt.Errorf("EPUB image %q: %w", member, err)
		}
		b.Resources[member] = book.Resource{MediaType: mediaTypes[member], Data: data}
	}
	return b, nil
}

func spineDocument(items map[string]manifestItem, id string) (manifestItem, error) {
	seen := make(map[string]bool)
	for id != "" && !seen[id] {
		seen[id] = true
		item, exists := items[id]
		if !exists {
			return manifestItem{}, fmt.Errorf("EPUB spine references missing manifest item %q", id)
		}
		switch item.MediaType {
		case "application/xhtml+xml", "text/html", "image/svg+xml":
			return item, nil
		}
		if item.Fallback == "" {
			return manifestItem{}, fmt.Errorf("unsupported EPUB spine type %q in %q", item.MediaType, item.Href)
		}
		id = item.Fallback
	}
	return manifestItem{}, fmt.Errorf("invalid EPUB spine fallback at %q", id)
}

func (p *publication) openMember(name string) (io.ReadCloser, error) {
	if p.encrypted[name] {
		return nil, fmt.Errorf("EPUB entry %q is encrypted", name)
	}
	file := p.files[name]
	if file == nil {
		return nil, fmt.Errorf("EPUB archive is missing %q", name)
	}
	in, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("open EPUB entry %q: %w", name, err)
	}
	return in, nil
}

func newXMLDecoder(in io.Reader) *xml.Decoder {
	decoder := xml.NewDecoder(transform.NewReader(in, unicode.BOMOverride(transform.Nop)))
	decoder.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		if strings.HasPrefix(strings.ToLower(charset), "utf-16") {
			return input, nil // The BOM decoder has already converted the input.
		}
		return nil, fmt.Errorf("unsupported EPUB XML charset %q", charset)
	}
	return decoder
}

func (p *publication) readXML(name string, dst any) error {
	in, err := p.openMember(name)
	if err != nil {
		return err
	}
	defer in.Close()
	decoder := newXMLDecoder(in)
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("read EPUB entry %q: %w", name, err)
	}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read EPUB entry %q: %w", name, err)
		}
		switch node := token.(type) {
		case xml.StartElement:
			return fmt.Errorf("EPUB entry %q contains an extra root element", name)
		case xml.CharData:
			if strings.TrimSpace(string(node)) != "" {
				return fmt.Errorf("EPUB entry %q has text after the root element", name)
			}
		}
	}
}

func (p *publication) readHTML(name string) (*html.Node, error) {
	in, err := p.openMember(name)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	markup, err := expandXHTMLTags(transform.NewReader(in, unicode.BOMOverride(transform.Nop)))
	if err != nil {
		return nil, fmt.Errorf("read EPUB entry %q: %w", name, err)
	}
	doc, err := html.ParseWithOptions(markup, html.ParseOptionEnableScripting(false))
	if err != nil {
		return nil, fmt.Errorf("read EPUB entry %q: %w", name, err)
	}
	return doc, nil
}

// HTML ignores the closing slash on non-void elements, including XHTML's
// empty title element. Expand these tags before parsing the document as HTML.
func expandXHTMLTags(in io.Reader) (io.Reader, error) {
	z := html.NewTokenizer(in)
	var out bytes.Buffer
	for {
		switch z.Next() {
		case html.ErrorToken:
			if err := z.Err(); err != io.EOF {
				return nil, err
			}
			return &out, nil
		case html.SelfClosingTagToken:
			raw := z.Raw()
			tag, _ := z.TagName()
			switch string(tag) {
			case "area", "base", "br", "col", "embed", "hr", "img", "input",
				"link", "meta", "param", "source", "track", "wbr":
				out.Write(raw)
			default:
				z.NextIsNotRawText()
				out.Write(raw[:len(raw)-2])
				out.WriteString("></")
				out.Write(tag)
				out.WriteByte('>')
			}
		default:
			out.Write(z.Raw())
		}
	}
}

func (p *publication) readEncryption() error {
	const name = "META-INF/encryption.xml"
	if p.files[name] == nil {
		return nil
	}
	var encryption struct {
		References []struct {
			URI string `xml:"URI,attr"`
		} `xml:"EncryptedData>CipherData>CipherReference"`
	}
	if err := p.readXML(name, &encryption); err != nil {
		return err
	}
	p.encrypted = make(map[string]bool)
	for _, reference := range encryption.References {
		if member, _, ok := resolveReference("", reference.URI); ok {
			p.encrypted[member] = true
		}
	}
	return nil
}

// resolveReference resolves a URL relative to a member without leaving the archive.
func resolveReference(base, href string) (member, fragment string, ok bool) {
	href = strings.TrimSpace(href)
	if href == "" {
		return "", "", false
	}
	ref, err := url.Parse(href)
	if err != nil || ref.IsAbs() || ref.Host != "" || strings.ContainsAny(ref.Path, "\\\x00") {
		return "", "", false
	}
	member = base
	switch {
	case strings.HasPrefix(ref.Path, "/"):
		member = path.Clean(strings.TrimPrefix(ref.Path, "/"))
	case ref.Path != "":
		member = path.Join(path.Dir(base), ref.Path)
	}
	if member == "" || member == "." || member == ".." || path.IsAbs(member) || strings.HasPrefix(member, "../") {
		return "", "", false
	}
	return member, ref.Fragment, true
}

func targetID(member, fragment string) string {
	ref := url.URL{Path: member, Fragment: fragment}
	return ref.String()
}

func firstText(values []string) string {
	for _, value := range values {
		if text := normalText(value); text != "" {
			return text
		}
	}
	return ""
}

func normalText(text string) string { return strings.Join(strings.Fields(text), " ") }

func hasWord(text, word string) bool {
	for _, part := range strings.Fields(text) {
		if part == word {
			return true
		}
	}
	return false
}
