package bookexport_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/bookexport"
	"ader/internal/bookfile"
)

func sampleDocument() bookexport.Document {
	return bookexport.Document{
		Filename: "New name.fb2.zip",
		Metadata: book.Metadata{Title: "A & B", Authors: []string{"First, Name", "Second"}, Series: "Roads", SeriesNumber: book.ParseSeriesNumber("02", false)},
		Book: &book.Book{
			Language: "en", CoverID: "images/cover.png",
			Resources: map[string]book.Resource{
				"images/cover.png": {MediaType: "image/png", Data: []byte("cover")},
				"../figure.jpg":    {MediaType: "image/jpeg", Data: []byte("figure")},
			},
			TOC: []book.TOCEntry{{Title: "Chapter One", TargetID: "path#chapter"}},
			Contents: []book.Block{
				{Kind: book.Section, ID: "path#chapter", Children: []book.Block{
					{Kind: book.ChapterTitle, Children: []book.Block{{Kind: book.Heading, Inlines: []book.Inline{{Text: "Chapter One"}}}}},
					{Inlines: []book.Inline{{Text: "Путь & <road>", Strong: true, Emphasis: true}, {Text: "link", Link: "#note 1"}, {Kind: book.LineBreak}, {Kind: book.Image, ResourceID: "../figure.jpg", Text: "a & b"}}},
					{Kind: book.Quotation, Children: []book.Block{{Inlines: []book.Inline{{Text: "Quote"}}}}},
					{Kind: book.Verse, Inlines: []book.Inline{{Text: "Verse"}}},
					{Kind: book.List, Children: []book.Block{{Kind: book.ListItem, Children: []book.Block{{Inlines: []book.Inline{{Text: "List entry"}}}}}}},
					{Kind: book.Preformatted, Inlines: []book.Inline{{Text: "Pre"}}},
					{Kind: book.Separator},
					{ID: "note 1", Inlines: []book.Inline{{Text: "Target"}, {Kind: book.Superscript}, {Text: "2"}, {Kind: book.ScriptEnd}}},
				}},
			},
		},
	}
}

func writeBook(t *testing.T, exporter bookexport.Exporter, doc bookexport.Document) (string, []byte) {
	t.Helper()
	var data bytes.Buffer
	if err := exporter.Write(context.Background(), &data, doc); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "output"+exporter.Format().Suffix)
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path, data.Bytes()
}

func TestFB2Content(t *testing.T) {
	doc := sampleDocument()
	path, data := writeBook(t, bookexport.FB2{}, doc)
	for _, token := range []string{"<title>", "<coverpage>", "<binary ", "<emphasis>", "<strong>", "<cite>", "<sup>", "<poem>", "<empty-line"} {
		if !bytes.Contains(data, []byte(token)) {
			t.Errorf("missing %s", token)
		}
	}
	got, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "A & B" || !slices.Equal(got.Authors, doc.Metadata.Authors) || got.Language != "en" || got.Series != "Roads" || got.SeriesNumber.String() != "02" || string(got.Resources[got.CoverID].Data) != "cover" {
		t.Fatalf("metadata or cover = %+v", got)
	}
	var text []string
	var link, target string
	var styled, image bool
	var visit func([]book.Block)
	visit = func(blocks []book.Block) {
		for _, b := range blocks {
			for _, run := range b.Inlines {
				if run.Text != "" {
					text = append(text, run.Text)
				}
				if run.Text == "Путь & <road>" {
					styled = run.Strong && run.Emphasis
				}
				if run.Text == "Target" {
					target = b.ID
				}
				if run.Text == "link" {
					link = run.Link
				}
				if run.Kind == book.Image {
					image = string(got.Resources[run.ResourceID].Data) == "figure"
				}
			}
			visit(b.Children)
		}
	}
	visit(got.Contents)
	if !styled || !image || target == "" || link != "#"+target || strings.Join(text, "|") != "Chapter One|Путь & <road>|link|a & b|Quote|Verse|List entry|Pre|Target|2" {
		t.Fatalf("content=%q, link=%q target=%q styled=%t image=%t", text, link, target, styled, image)
	}
}

func TestFB2ZIPMember(t *testing.T) {
	path, data := writeBook(t, bookexport.FB2ZIP{}, sampleDocument())
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) != 1 || z.File[0].Name != "New name.fb2" {
		t.Fatalf("archive = %+v, %v", z, err)
	}
	got, err := bookfile.Open(path)
	if err != nil || got.Title != "A & B" {
		t.Fatalf("reopened = %+v, %v", got, err)
	}
}

func TestEPUBOutput(t *testing.T) {
	doc := sampleDocument()
	doc.Metadata.SeriesNumber = book.ParseSeriesNumber("2.10", true)
	doc.Book.TOC[0].Children = []book.TOCEntry{{Title: "Notes", TargetID: "note 1"}}
	path, data := writeBook(t, bookexport.EPUB{}, doc)
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if z.File[0].Name != "mimetype" || z.File[0].Method != zip.Store {
		t.Fatalf("first entry = %+v", z.File[0])
	}
	members := map[string]string{}
	for _, entry := range z.File {
		r, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		members[entry.Name] = string(body)
	}
	if members["mimetype"] != "application/epub+zip" || !strings.Contains(members["META-INF/container.xml"], "book.opf") ||
		!strings.Contains(members["book.opf"], `properties="nav"`) || !strings.Contains(members["book.opf"], `properties="cover-image"`) ||
		!strings.Contains(members["book.opf"], "<spine>") || !strings.Contains(members["nav.xhtml"], `epub:type="toc"`) {
		t.Fatalf("invalid EPUB: %+v", members)
	}
	metadata, err := bookfile.ReadMetadata(path)
	if err != nil || metadata.Title != "A & B" || metadata.Series != "Roads" || metadata.SeriesNumber.String() != "2.10" || !slices.Equal(metadata.Authors, doc.Metadata.Authors) {
		t.Fatalf("metadata = %+v, %v", metadata, err)
	}
	got, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Language != "en" || len(got.TOC) != 1 || got.TOC[0].Title != "Chapter One" || len(got.TOC[0].Children) != 1 ||
		got.TOC[0].Children[0].Title != "Notes" || string(got.Resources[got.CoverID].Data) != "cover" {
		t.Fatalf("navigation = %+v, cover = %q", got.TOC, got.CoverID)
	}
	checkHTMLBook(t, got)
}

func checkHTMLBook(t *testing.T, got *book.Book) {
	t.Helper()
	var text []string
	var image, styled bool
	var link string
	targets := map[string]bool{}
	var visit func([]book.Block)
	visit = func(blocks []book.Block) {
		for _, b := range blocks {
			targets[b.ID] = true
			for _, run := range b.Inlines {
				targets[run.ID] = true
				if run.Text != "" {
					text = append(text, run.Text)
				}
				if run.Text == "Путь & <road>" {
					styled = run.Strong && run.Emphasis
				}
				if run.Text == "link" {
					link = run.Link
				}
				if run.Kind == book.Image {
					image = got.Resources[run.ResourceID].MediaType == "image/jpeg"
				}
			}
			visit(b.Children)
		}
	}
	visit(got.Contents)
	if !styled || !image || link == "" || !targets[strings.TrimPrefix(link, "#")] || !targets[got.TOC[0].TargetID] ||
		!strings.Contains(strings.Join(text, "|"), "Путь & <road>|link|a & b|Quote|Verse|List entry|Pre|Target|2") {
		t.Fatalf("text=%q, targets=%v, link=%q, styled=%t image=%t", text, targets, link, styled, image)
	}
}

func TestFB2InlineTarget(t *testing.T) {
	doc := sampleDocument()
	run := &doc.Book.Contents[0].Children[1].Inlines[0]
	run.ID = "inline"
	doc.Book.Contents[0].Children[1].Inlines[1].Link = "#inline"
	path, data := writeBook(t, bookexport.FB2{}, doc)
	got, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	paragraph := got.Contents[0].Children[1]
	if paragraph.ID == "" || !bytes.Contains(data, []byte(`id="`+paragraph.ID+`"`)) ||
		!bytes.Contains(data, []byte(`l:href="#`+paragraph.ID+`"`)) || bytes.Contains(data, []byte("ader-anchor-")) {
		t.Fatalf("missing standard XML target for inline: %s", data)
	}
}

func TestCrossFormatChapterNavigation(t *testing.T) {
	doc := sampleDocument()
	doc.Book.TOC = nil
	doc.Book.Contents = append(doc.Book.Contents, book.Block{Kind: book.Section, Children: []book.Block{
		{Kind: book.ChapterTitle, Children: []book.Block{{Kind: book.Heading, Inlines: []book.Inline{{Text: "Два"}}}}},
		{Inlines: []book.Inline{{Text: "Second chapter"}}},
	}})
	path, _ := writeBook(t, bookexport.EPUB{}, doc)
	got, err := bookfile.Open(path)
	if err != nil || len(got.TOC) != 2 || got.TOC[0].Title != "Chapter One" || got.TOC[1].Title != "Два" {
		t.Fatalf("chapter navigation = %+v, %v", got, err)
	}
}

func TestFB2BodyTitle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source.fb2")
	input := `<FictionBook><description><title-info><book-title>North</book-title><author><nickname>Ada</nickname></author></title-info></description>
	<body><title><p>North</p></title><section><title><p>First</p></title><p>Text</p></section>
	<section><title><p>Second</p></title><p>More</p></section></body></FictionBook>`
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	source, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := bookexport.Document{Book: source, Metadata: book.Metadata{Title: source.Title, Authors: source.Authors}, Filename: "North.fb2.zip"}
	for _, format := range []bookexport.Exporter{bookexport.FB2{}, bookexport.FB2ZIP{}} {
		out, _ := writeBook(t, format, doc)
		got, err := bookfile.Open(out)
		if err != nil || len(got.Contents) != 3 || got.Contents[0].Kind != book.TitlePage || got.Contents[1].Kind != book.Section || got.Contents[2].Kind != book.Section {
			t.Errorf("%s contents = %+v, %v", format.Format().Name, got, err)
		}
	}
}

func TestFB2BodyTitleOnlySection(t *testing.T) {
	doc := sampleDocument()
	doc.Book.Contents[0].Children = doc.Book.Contents[0].Children[:1]
	_, data := writeBook(t, bookexport.FB2{}, doc)
	if bytes.Contains(data, []byte("</title></section>")) {
		t.Fatal("missing content after section title")
	}
}
