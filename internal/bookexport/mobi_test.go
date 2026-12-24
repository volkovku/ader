package bookexport_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/bookexport"
	"ader/internal/bookfile"
)

func TestMOBIOutput(t *testing.T) {
	doc := sampleDocument()
	doc.Book.Contents = append(doc.Book.Contents, book.Block{Inlines: []book.Inline{{Text: strings.Repeat("много ", 900)}}})
	picture := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var cover, figure bytes.Buffer
	if err := png.Encode(&cover, picture); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&figure, picture, nil); err != nil {
		t.Fatal(err)
	}
	doc.Book.Resources[doc.Book.CoverID] = book.Resource{MediaType: "image/png", Data: cover.Bytes()}
	doc.Book.Resources["../figure.jpg"] = book.Resource{MediaType: "image/jpeg", Data: figure.Bytes()}
	path, data := writeBook(t, bookexport.MOBI{}, doc)
	if string(data[60:68]) != "BOOKMOBI" {
		t.Fatal("missing PalmDB type")
	}
	count := int(binary.BigEndian.Uint16(data[76:]))
	offsets := make([]int, count+1)
	for i := 0; i < count; i++ {
		offsets[i] = int(binary.BigEndian.Uint32(data[78+8*i:]))
		if offsets[i] < 78+count*8 || offsets[i] >= len(data) || i > 0 && offsets[i] <= offsets[i-1] {
			t.Fatalf("offsets = %v", offsets)
		}
	}
	offsets[count] = len(data)
	header := data[offsets[0]:offsets[1]]
	textCount := int(binary.BigEndian.Uint16(header[8:]))
	if string(header[16:20]) != "MOBI" || binary.BigEndian.Uint32(header[28:]) != 65001 ||
		textCount < 2 || binary.BigEndian.Uint16(header[12:]) != 0 || !bytes.Contains(header, []byte("EXTH")) {
		t.Fatalf("invalid MOBI header, text count %d", textCount)
	}
	nameEnd := int(binary.BigEndian.Uint32(header[84:])) + int(binary.BigEndian.Uint32(header[88:]))
	if nameEnd >= len(header) || header[nameEnd] != 0 {
		t.Fatal("full name is not NUL terminated")
	}
	text := data[offsets[1]:offsets[textCount+1]]
	if !bytes.Contains(text, []byte("Путь")) || !bytes.Contains(text, []byte("recindex=")) || !bytes.Contains(text, []byte("filepos=")) {
		t.Fatal("missing UTF-8 text, image or file position")
	}
	got, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "A & B" || !slices.Equal(got.Authors, doc.Metadata.Authors) || got.Language != "en" ||
		len(got.TOC) != 1 || got.TOC[0].Title != "Chapter One" || !bytes.Equal(got.Resources[got.CoverID].Data, cover.Bytes()) {
		t.Fatalf("missing metadata, TOC or cover: %+v", got)
	}
	checkHTMLBook(t, got)
}

func TestMOBISizeLimit(t *testing.T) {
	doc := sampleDocument()
	doc.Metadata.Title = strings.Repeat("a", 8<<20)
	if err := (bookexport.MOBI{}).Write(context.Background(), io.Discard, doc); err == nil {
		t.Fatal("accepted oversized header")
	}
}

func TestMOBIChapterNavigation(t *testing.T) {
	doc := sampleDocument()
	doc.Book.TOC = nil
	doc.Book.Contents = append(doc.Book.Contents, book.Block{Kind: book.Section, Children: []book.Block{
		{Kind: book.ChapterTitle, Children: []book.Block{{Kind: book.Heading, Inlines: []book.Inline{{Text: "Два"}}}}},
		{Inlines: []book.Inline{{Text: "Second chapter"}}},
	}})
	path, _ := writeBook(t, bookexport.MOBI{}, doc)
	got, err := bookfile.Open(path)
	if err != nil || len(got.TOC) != 2 || got.TOC[0].Title != "Chapter One" || got.TOC[1].Title != "Два" {
		t.Fatalf("chapter navigation = %+v, %v", got, err)
	}
}

func TestMOBIUnlinkedGroup(t *testing.T) {
	doc := sampleDocument()
	doc.Book.TOC = []book.TOCEntry{{Title: "Part I", Children: []book.TOCEntry{
		{Title: "One", TargetID: "path#chapter"}, {Title: "Two", TargetID: "note 1"},
	}}}
	path, _ := writeBook(t, bookexport.MOBI{}, doc)
	got, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TOC) != 2 || got.TOC[0].Title != "One" || got.TOC[1].Title != "Two" || got.TOC[0].TargetID == "" || got.TOC[1].TargetID == "" {
		t.Fatalf("TOC = %+v", got.TOC)
	}
	var visit func([]book.Block)
	visit = func(blocks []book.Block) {
		for _, b := range blocks {
			for _, run := range b.Inlines {
				if run.Text == "Part I" || run.Text == "One" || run.Text == "Two" {
					t.Fatalf("TOC repeated in body: %q", run.Text)
				}
			}
			visit(b.Children)
		}
	}
	visit(got.Contents)
}
