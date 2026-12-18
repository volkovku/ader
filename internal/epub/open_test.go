package epub

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"

	"ader/internal/book"

	"golang.org/x/net/html"
)

func TestFormattingElements(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<dl><dt>Term</dt><dd><p>Definition</p></dd></dl>
<pre>  x

	y</pre><hr id="break"><p>A <q>quote</q> x<sup><b>2</b></sup> H<sub>2</sub>O</p>`))
	if err != nil {
		t.Fatal(err)
	}
	reader := contentReader{member: "book.xhtml"}
	blocks := reader.blocks(firstElement(doc, "body"), book.Inline{})
	if len(blocks) != 4 || blocks[0].Kind != book.List || len(blocks[0].Children) != 2 ||
		blocks[0].Children[0].Kind != book.Definition || blocks[0].Children[1].Kind != book.Definition ||
		blocks[1].Kind != book.Preformatted || blocks[2].Kind != book.Separator || blocks[2].ID != "book.xhtml#break" {
		t.Fatalf("unexpected blocks: %+v", blocks)
	}
	pre := blocks[1].Inlines
	if len(pre) != 5 || pre[0].Text != "  x" || pre[1].Kind != book.LineBreak || pre[3].Kind != book.LineBreak || pre[4].Text != "\ty" {
		t.Fatalf("preformatted lines: %+v", pre)
	}
	runs := blocks[3].Inlines
	if len(runs) != 11 || !runs[1].Quotation || runs[3].Kind != book.Superscript || !runs[4].Strong ||
		runs[5].Kind != book.ScriptEnd || runs[7].Kind != book.Subscript || runs[9].Kind != book.ScriptEnd || runs[10].Text != "O" {
		t.Fatalf("formatted inlines: %+v", runs)
	}
}

func TestChapterHeadingAfterLeadingThematicBreak(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<body><hr id="divider"><p id="heading">Chapter</p><p>Name</p><p>Text</p></body>`))
	if err != nil {
		t.Fatal(err)
	}
	reader := contentReader{member: "book.xhtml"}
	blocks := formatChapterTitle(reader.blocks(firstElement(doc, "body"), book.Inline{}), "Chapter Name")
	if len(blocks) != 3 || blocks[0].Kind != book.Separator || blocks[0].ID != "book.xhtml#divider" ||
		blocks[1].Kind != book.ChapterTitle || len(blocks[1].Children) != 2 ||
		blocks[1].Children[0].ID != "book.xhtml#heading" || blocks[2].Kind != book.Paragraph {
		t.Fatalf("unexpected chapter structure: %+v", blocks)
	}
}

func TestEmptyScriptDoesNotCreateParagraph(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<sup></sup><sub> <span></span> </sub><p id="x">next</p><p>a<sup id="anchor"></sup>b</p>`))
	if err != nil {
		t.Fatal(err)
	}
	reader := contentReader{member: "book.xhtml"}
	blocks := reader.blocks(firstElement(doc, "body"), book.Inline{})
	if len(blocks) != 2 || blocks[0].ID != "book.xhtml#x" {
		t.Fatalf("empty scripts created content before the target: %+v", blocks)
	}
	want := []book.Inline{{Text: "a"}, {ID: "book.xhtml#anchor"}, {Text: "b"}}
	if !reflect.DeepEqual(blocks[1].Inlines, want) {
		t.Fatalf("empty script delimiters or missing anchor: %+v", blocks[1].Inlines)
	}
}

func TestOpenEPUB3(t *testing.T) {
	filename := fixture(t, map[string]string{
		"OPS/book.opf": `<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
		  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
		    <dc:title>  Test Book </dc:title><dc:creator>Jane Doe</dc:creator><dc:language>en</dc:language>
		  </metadata>
		  <manifest>
		    <item id="second" href="Text/second.xhtml" media-type="application/xhtml+xml"/>
		    <item id="first" href="Text/first%20chapter.xhtml" media-type="application/xhtml+xml"/>
		    <item id="nav" href="Nav/list.xhtml" media-type="application/xhtml+xml" properties="nav"/>
		    <item id="cover" href="cover.png" media-type="image/png" properties="cover-image"/>
		  </manifest>
		  <spine><itemref idref="first"/><itemref idref="nav" linear="no"/><itemref idref="second"/></spine>
		</package>`,
		"OPS/Text/first chapter.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body>
		  <section><h1 id="a">Opening</h1><p>Hello&nbsp;<em>world</em><br/>A <strong>line</strong>.
		  <a href="second.xhtml#b">Next</a><img src="../cover.png" alt="A cover"/></p>
		  <blockquote>Quoted text</blockquote><ol><li>List item</li></ol></section>
		  <script>never included</script>
		</body></html>`,
		"OPS/Text/second.xhtml": `<html><body><h1 id="b">Second</h1><p>Fin.</p></body></html>`,
		"OPS/Nav/list.xhtml": `<html xmlns:epub="http://www.idpf.org/2007/ops"><body>
		  <nav epub:type="landmarks"><ol><li><a href="../cover.png">Cover</a></li></ol></nav>
		  <nav epub:type="toc"><ol><li><span>Part</span><ol>
		    <li><a href="../Text/first%20chapter.xhtml#a">Chapter <strong>One</strong></a></li>
		    <li><a href="../Text/second.xhtml#b">Chapter Two</a></li>
		  </ol></li></ol></nav>
		</body></html>`,
		"OPS/cover.png": "cover bytes",
	})
	got, err := Open(filename)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Test Book" || got.Language != "en" || !reflect.DeepEqual(got.Authors, []string{"Jane Doe"}) {
		t.Fatalf("unexpected metadata: %+v", got)
	}
	if len(got.Contents) != 2 || got.Contents[0].ID != "OPS/Text/first%20chapter.xhtml" ||
		got.Contents[1].ID != "OPS/Text/second.xhtml" {
		t.Fatalf("unexpected spine: %+v", got.Contents)
	}
	wantTOC := []book.TOCEntry{{Title: "Part", Children: []book.TOCEntry{
		{Title: "Chapter One", TargetID: "OPS/Text/first%20chapter.xhtml#a"},
		{Title: "Chapter Two", TargetID: "OPS/Text/second.xhtml#b"},
	}}}
	if !reflect.DeepEqual(got.TOC, wantTOC) {
		t.Fatalf("TOC = %+v, want %+v", got.TOC, wantTOC)
	}
	section := got.Contents[0].Children[0].Children
	if len(section) != 4 || section[0].Kind != book.ChapterTitle || section[2].Kind != book.Quotation ||
		section[3].Kind != book.List || section[3].Children[0].Kind != book.ListItem {
		t.Fatalf("unexpected section: %+v", section)
	}
	var emphasis, strong, lineBreak, link, image bool
	for _, run := range section[1].Inlines {
		emphasis = emphasis || (run.Emphasis && run.Text == "world")
		strong = strong || (run.Strong && run.Text == "line")
		lineBreak = lineBreak || run.Kind == book.LineBreak
		link = link || run.Link == "#OPS/Text/second.xhtml#b"
		image = image || (run.Kind == book.Image && run.ResourceID == "OPS/cover.png" && run.Text == "A cover")
	}
	cover := got.Resources[got.CoverID]
	if !emphasis || !strong || !lineBreak || !link || !image ||
		cover.MediaType != "image/png" || string(cover.Data) != "cover bytes" {
		t.Fatalf("unexpected inlines or cover: %+v, %+v", section[1].Inlines, cover)
	}
}

func TestOpenEPUB2(t *testing.T) {
	filename := fixture(t, map[string]string{
		"OPS/book.opf": `<package version="2.0"><metadata><meta name="cover" content="cover"/></metadata>
		  <manifest><item id="main" href="read.xhtml" media-type="application/xhtml+xml"/>
		    <item id="toc" href="index.ncx" media-type="application/x-dtbncx+xml"/>
		    <item id="cover" href="cover.jpg" media-type="image/jpeg"/>
		  </manifest><spine toc="toc"><itemref idref="main"/></spine></package>`,
		"OPS/read.xhtml": `<html><body><p id="jump">Text</p></body></html>`,
		"OPS/index.ncx": `<ncx><navMap><navPoint><navLabel><text>First chapter</text></navLabel>
		  <content src="read.xhtml#jump"/><navPoint><navLabel><text>Section</text></navLabel>
		  <content src="read.xhtml#jump"/></navPoint></navPoint></navMap></ncx>`,
		"OPS/cover.jpg": "legacy cover",
		"META-INF/encryption.xml": `<encryption><EncryptedData>
		  <CipherData><CipherReference URI="OPS/font.otf"/></CipherData>
		</EncryptedData></encryption>`,
	})
	got, err := Open(filename)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TOC) != 1 || got.TOC[0].Title != "First chapter" || got.TOC[0].TargetID != "OPS/read.xhtml#jump" ||
		len(got.TOC[0].Children) != 1 || got.CoverID != "OPS/cover.jpg" {
		t.Fatalf("unexpected legacy TOC or cover: %+v, %q", got.TOC, got.CoverID)
	}
	if target := got.Contents[0].Children[0]; target.Kind != book.Paragraph {
		t.Fatalf("ordinary text with a different TOC label was formatted as a heading: %+v", target)
	}
}

func TestReadMetadataBeforeManifest(t *testing.T) {
	const prefix = `<package><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
	  <dc:creator> First Author </dc:creator><dc:title> Book title </dc:title>
	  <meta property="dcterms:modified">Ignored</meta><dc:creator>Second Author</dc:creator>
	  <meta name="calibre:series" content="Legacy"/>
	  <meta name="calibre:series_index" content="9"/>
	  <meta property="group-position" refines="#series">2.10</meta>
	  <meta property="belongs-to-collection" id="series">Example</meta>
	  <meta property="collection-type" refines="#series">series</meta>
	  </metadata>`
	want := book.Metadata{
		Title: "Book title", Authors: []string{"First Author", "Second Author"},
		Series: "Example", SeriesNumber: book.ParseSeriesNumber("2.10", true),
	}
	in := io.MultiReader(strings.NewReader(prefix), iotest.ErrReader(errors.New("read past package metadata")))
	if got, err := readMetadata(in); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("streamed metadata = %+v, error = %v, want %+v", got, err, want)
	}

	filename := fixture(t, map[string]string{
		"OPS/book.opf": prefix + "<manifest>",
	})
	got, err := ReadMetadata(filename)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("metadata = %+v, error = %v, want %+v", got, err, want)
	}
	if _, err := Open(filename); err == nil {
		t.Fatal("an incomplete book should only be accepted by the metadata reader")
	}
}

func TestTC19_ReadModernAndCalibreSeriesMetadata(t *testing.T) {
	const ignoredCollection = `
		<meta property="belongs-to-collection" id="rejected">Rejected</meta>
		<meta property="collection-type" refines="#rejected">other</meta>
		<meta property="group-position" refines="#rejected">1</meta>`
	const namedCollection = `
		<meta property="belongs-to-collection" id="named">Named collection</meta>
		<meta property="collection-type" refines="#named">series</meta>
		<meta property="group-position" refines="#named">invalid</meta>`
	const calibreSeries = `
		<meta name="calibre:series" content="Legacy"/>
		<meta name="calibre:series_index" content="1.5"/>`
	for _, tc := range []struct {
		name, metadata, series string
		number                 *book.SeriesNumber
	}{
		{
			name: "first eligible numbered collection",
			metadata: ignoredCollection + namedCollection + calibreSeries + `
				<meta property="group-position" refines="#modern">2.10</meta>
				<meta property="belongs-to-collection" id="modern">Modern</meta>
				<meta property="collection-type" refines="#modern">set</meta>
				<meta property="belongs-to-collection" id="later">Later</meta>
				<meta property="group-position" refines="#later">4</meta>`,
			series: "Modern", number: book.ParseSeriesNumber("2.10", true),
		},
		{
			name:     "numbered Calibre series precedes unnumbered collection",
			metadata: ignoredCollection + namedCollection + calibreSeries,
			series:   "Legacy", number: book.ParseSeriesNumber("1.5", false),
		},
		{
			name: "Calibre index without a name precedes unnumbered collection",
			metadata: ignoredCollection + namedCollection + `
				<meta name="calibre:series_index" content="5"/>`,
			number: book.ParseSeriesNumber("5", false),
		},
		{
			name: "first eligible collection without valid position",
			metadata: ignoredCollection + namedCollection + `
				<meta property="belongs-to-collection">Another name</meta>
				<meta name="calibre:series_index" content="invalid"/>
				<meta property="group-position">10</meta>`,
			series: "Named collection",
		},
		{
			name: "untyped collection without group position",
			metadata: ignoredCollection + `<meta property="belongs-to-collection">Untyped</meta>
				<meta name="calibre:series" content="Legacy without index"/>`,
			series: "Untyped",
		},
		{
			name: "Calibre name without position",
			metadata: ignoredCollection + `<meta name="calibre:series" content="Legacy without index"/>
				<meta name="calibre:series_index" content="invalid"/>`,
			series: "Legacy without index",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := strings.NewReader(`<package><metadata><title>Book</title>` + tc.metadata + `</metadata>`)
			got, err := readMetadata(in)
			want := book.Metadata{Title: "Book", Series: tc.series, SeriesNumber: tc.number}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("metadata = %+v, error = %v, want %+v", got, err, want)
			}
		})
	}
}

func TestOpenXHTMLWithSelfClosingTitleAndWrappedParagraphs(t *testing.T) {
	filename := fixture(t, map[string]string{
		"OPS/book.opf": `<package version="2.0"><manifest>
		  <item id="chapter" href="read.xhtml" media-type="application/xhtml+xml"/>
		  <item id="toc" href="index.ncx" media-type="application/x-dtbncx+xml"/>
		  </manifest><spine toc="toc"><itemref idref="chapter"/></spine></package>`,
		"OPS/read.xhtml": `<?xml version="1.0" encoding="UTF-8"?>
		  <html xmlns="http://www.w3.org/1999/xhtml">
		    <head><title/><link rel="stylesheet" href="style.css"/></head>
		    <body><span id="chapter"><div><p>1</p><p>Opening</p></div><p/>
		    <p><em>First&nbsp;paragraph</em></p><p>Second<br/>paragraph</p></span></body>
		  </html>`,
		"OPS/index.ncx": `<ncx><navMap><navPoint><navLabel><text>1 Opening</text></navLabel>
		  <content src="read.xhtml#chapter"/></navPoint></navMap></ncx>`,
	})
	got, err := Open(filename)
	if err != nil {
		t.Fatal(err)
	}
	wrapper := got.Contents[0].Children[0]
	if wrapper.ID != "OPS/read.xhtml#chapter" || len(got.TOC) != 1 || got.TOC[0].TargetID != wrapper.ID {
		t.Fatalf("unexpected section or navigation: %+v, %+v", wrapper, got.TOC)
	}
	if len(wrapper.Children) != 3 {
		t.Fatalf("wrapped paragraphs were combined or lost: %+v", wrapper.Children)
	}
	heading := wrapper.Children[0].Children[0]
	if heading.Kind != book.ChapterTitle || len(heading.Children) != 2 || heading.Children[0].Inlines[0].Text != "1" ||
		heading.Children[1].Inlines[0].Text != "Opening" {
		t.Fatalf("number and title were not kept as a single heading: %+v", heading)
	}
	first := wrapper.Children[1].Inlines
	second := wrapper.Children[2].Inlines
	if len(first) != 1 || first[0].Text != "First paragraph" || !first[0].Emphasis ||
		len(second) != 3 || second[0].Text != "Second" || second[1].Kind != book.LineBreak || second[2].Text != "paragraph" {
		t.Fatalf("unexpected paragraph content: %+v, %+v", first, second)
	}
}

func TestRejectUnsupportedSpine(t *testing.T) {
	const opf = `<package><manifest>
	  <item id="text" href="read.xhtml" media-type="application/xhtml+xml"/>
	</manifest><spine><itemref idref="text"/></spine></package>`
	for _, tc := range []struct {
		name, want string
		members    map[string]string
	}{
		{"missing member", "missing", map[string]string{"OPS/book.opf": opf}},
		{"malformed package", "extra root element", map[string]string{"OPS/book.opf": opf + "<extra/>"}},
		{"encrypted content", "encrypted", map[string]string{
			"OPS/book.opf": opf, "OPS/read.xhtml": "ciphertext",
			"META-INF/encryption.xml": `<encryption><EncryptedData><CipherData>
			  <CipherReference URI="OPS/read.xhtml"/></CipherData></EncryptedData></encryption>`,
		}},
		{"external content", "unsupported location", map[string]string{
			"OPS/book.opf": strings.Replace(opf, "read.xhtml", "https://example.com/read.xhtml", 1),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Open(fixture(t, tc.members))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Open error = %v, want %q", err, tc.want)
			}
		})
	}
}

func fixture(t *testing.T, members map[string]string) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "book.epub")
	file, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	add := func(name, data string, method uint16) {
		t.Helper()
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	add("mimetype", "application/epub+zip", zip.Store)
	add("META-INF/container.xml", `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
	  <rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`, zip.Deflate)
	for name, data := range members {
		add(name, data, zip.Deflate)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return filename
}
