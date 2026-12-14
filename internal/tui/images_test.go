package tui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"reflect"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/history"
)

func TestImagePaginationAndTextFallback(t *testing.T) {
	picture := func(id, alt string) book.Block {
		return book.Block{Kind: book.Paragraph, Inlines: []book.Inline{{Kind: book.Image, ResourceID: id, Text: alt}}}
	}
	b := &book.Book{Title: "Book", CoverID: "cover", Contents: []book.Block{
		picture("cover", ""),
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "Before"}}},
		picture("illustration", "A drawing"),
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "After"}}},
		picture("trailing", ""),
	}}
	source := readingLines(b)
	theme := Theme{ParagraphSpacing: 1}
	textOnly := reader{sourceLines: source}
	textOnly.paginate(20, 20, 1, theme)
	if got := textOnly.pageText(1, 20); got != "Book\nBefore\n\n[A drawing]\n\nAfter" {
		t.Fatalf("fallback = %q", got)
	}

	imageSize := image.Config{Width: 10, Height: 100}
	r := reader{
		sourceLines: source,
		graphics:    &terminalGraphics{},
		images: bookImages{
			"cover":        {size: imageSize},
			"illustration": {size: imageSize},
			"trailing":     {size: imageSize},
		},
	}
	r.paginate(20, 5, 1, theme)
	var displayed []string
	for page := 1; page <= r.totalPages; page++ {
		for _, p := range r.pageImages(nil, page, 2, 3, 20) {
			displayed = append(displayed, p.id)
			if p.y < 3 || p.y+p.rows > 8 || p.x != 2+(20-p.cols)/2 {
				t.Fatalf("image crosses the page area or is off-center: %+v", p)
			}
			if p.id != "cover" {
				pageRows := r.lines[r.pageStarts[page-1]:r.pageStarts[page]]
				top, bottom := p.y-3, p.y-3+p.rows
				if top < 1 || bottom >= len(pageRows) {
					t.Fatalf("image margins cross the page boundary: %+v", p)
				}
				offset := pageRows[top].offset
				if pageRows[top-1] != (line{offset: offset, imageBlockRows: p.rows + 2}) ||
					pageRows[bottom] != (line{offset: offset}) {
					t.Fatalf("expected one blank row above and below %q", p.id)
				}
			}
			if r.pageAtPosition(r.pagePosition(page)) != page {
				t.Fatalf("opening the saved position for page %d finds page %d", page, r.pageAtPosition(r.pagePosition(page)))
			}
		}
	}
	if want := []string{"cover", "illustration", "trailing"}; !reflect.DeepEqual(displayed, want) {
		t.Fatalf("images = %v, want %v", displayed, want)
	}
	if !strings.Contains(r.pageText(1, 20), "Book") {
		t.Fatal("cover pushed the opening text onto a page with the same reading position")
	}
	for _, row := range textOnly.lines {
		if row.text == "After" && !strings.Contains(r.pageText(r.pageAtPosition(history.Position{Offset: row.offset}), 20), "After") {
			t.Fatal("enabling graphics changed the saved position of the text")
		}
	}
}

func TestImageMarginsReuseParagraphSpacing(t *testing.T) {
	b := &book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "Before"}}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Kind: book.Image, ResourceID: "image"}}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "After"}}},
	}}
	r := reader{
		sourceLines: readingLines(b),
		images:      bookImages{"image": {size: image.Config{Width: 80, Height: 8}}},
	}
	r.paginate(20, 8, 1, Theme{ParagraphSpacing: 2})
	placements := r.pageImages(nil, 1, 0, 0, 20)
	if len(placements) != 1 || placements[0].y != 2 || placements[0].rows != 1 ||
		len(r.lines) != 5 || r.lines[4].text != "After" {
		t.Fatalf("paragraph spacing should yield to the image margins: %+v", r.lines)
	}

	r.paginate(20, 1, 1, Theme{ParagraphSpacing: 2})
	if placements := r.pageImages(nil, 2, 0, 0, 20); len(placements) != 1 || placements[0].rows != 1 {
		t.Fatalf("image should fit on a one-row page: %+v", placements)
	}
}

func TestIllustrationsStayOnTheirSideOfThematicBreak(t *testing.T) {
	imageBlock := func(id string) book.Block {
		return book.Block{Inlines: []book.Inline{{Kind: book.Image, ResourceID: id}}}
	}
	b := &book.Book{Contents: []book.Block{
		imageBlock("closing"),
		{Kind: book.Separator},
		imageBlock("opening"),
		{Inlines: []book.Inline{{Text: "Text"}}},
	}}
	size := image.Config{Width: 80, Height: 8}
	r := reader{
		sourceLines: readingLines(b),
		images:      bookImages{"closing": {size: size}, "opening": {size: size}},
	}
	r.paginate(20, 10, 1, Theme{})
	var order []string
	for _, row := range r.lines {
		switch {
		case row.image.id != "":
			order = append(order, row.image.id)
		case row.text != "":
			order = append(order, row.text)
		}
	}
	if want := []string{"closing", "***", "opening", "Text"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("reading order = %q, want %q", order, want)
	}
}

func TestChapterMovesWithOpeningIllustration(t *testing.T) {
	for _, tc := range []struct {
		name         string
		imageWidth   int
		pageHeight   int
		wantImageRow int
		wantRows     int
	}{
		{name: "image block crosses boundary", imageWidth: 400, pageHeight: 6, wantImageRow: 4, wantRows: 1},
		{name: "tall image is resized", imageWidth: 10, pageHeight: 7, wantImageRow: 4, wantRows: 2},
		{name: "short page reduces heading margins", imageWidth: 10, pageHeight: 4, wantImageRow: 2, wantRows: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &book.Book{Contents: []book.Block{
				{Inlines: []book.Inline{{Text: "Intro"}}},
				{Kind: book.ChapterTitle, Children: []book.Block{{Inlines: []book.Inline{{Text: "Chapter"}}}}},
				{Inlines: []book.Inline{{Kind: book.Image, ResourceID: "image"}}},
				{Inlines: []book.Inline{{Text: "Body"}}},
			}}
			r := reader{
				sourceLines: readingLines(b),
				images:      bookImages{"image": {size: image.Config{Width: tc.imageWidth, Height: 40}}},
			}
			r.paginate(20, tc.pageHeight, 1, Theme{Chapter: ChapterStyle{SpaceAbove: 1, SpaceBelow: 1}})
			if got := r.pageText(1, 20); got != "Intro" {
				t.Fatalf("chapter stayed on the first page: %q", got)
			}
			if page := r.chapterPage(chapterEntries(r.sourceLines)[0]); page != 2 {
				t.Fatalf("chapter on page %d, want 2", page)
			}
			pictures := r.pageImages(nil, 2, 0, 0, 20)
			if len(pictures) != 1 || pictures[0].y != tc.wantImageRow || pictures[0].rows != tc.wantRows {
				t.Fatalf("opening illustration placement = %+v", pictures)
			}
		})
	}
}

func TestKittyGraphicsLifecycle(t *testing.T) {
	var jpegData, out bytes.Buffer
	pixels := image.NewRGBA(image.Rect(0, 0, 12, 16))
	pixels.Set(1, 2, color.White)
	if err := jpeg.Encode(&jpegData, pixels, nil); err != nil {
		t.Fatal(err)
	}
	images := readImageSizes(map[string]book.Resource{
		"cover":   {Data: jpegData.Bytes()},
		"damaged": {Data: []byte("broken")},
	})
	if len(images) != 1 {
		t.Fatalf("decoded %d image headers, want 1", len(images))
	}
	g := terminalGraphics{out: &out, firstID: 9, nextID: 9}
	placements := []imagePlacement{{pageImage{"cover", 4, 3}, 7, 5}}
	var flush func()
	afterFlush := func(draw func()) { flush = draw }
	g.show("book", 80, 24, placements, images, afterFlush)
	if out.Len() != 0 || flush == nil {
		t.Fatal("placement should wait for the text layout to flush")
	}
	flush()
	prefix := "\x1b7\x1b[6;8H\x1b_Ga=T,t=d,f=100,i=9,c=4,r=3,C=1,q=2,m=0;"
	suffix := "\x1b\\\x1b8"
	frame := out.String()
	if !strings.HasPrefix(frame, prefix) || !strings.HasSuffix(frame, suffix) {
		t.Fatalf("unexpected placement %q", frame)
	}
	data, err := base64.StdEncoding.DecodeString(frame[len(prefix) : len(frame)-len(suffix)])
	if err != nil {
		t.Fatal(err)
	}
	converted, err := png.Decode(bytes.NewReader(data))
	if err != nil || converted.Bounds() != pixels.Bounds() {
		t.Fatalf("invalid PNG conversion: %v", err)
	}

	out.Reset()
	flush = nil
	g.show("book", 80, 24, placements, images, afterFlush)
	if out.Len() != 0 || flush != nil {
		t.Fatal("unchanged view retransmitted the image")
	}
	g.show("book", 80, 24, nil, images, afterFlush)
	if got := out.String(); got != "\x1b_Ga=d,d=I,i=9,q=2\x1b\\" {
		t.Fatalf("unexpected deletion %q", got)
	}

	out.Reset()
	g.show("book", 80, 24, placements, images, afterFlush)
	g.show("book", 80, 24, nil, images, afterFlush)
	flush()
	if out.Len() != 0 {
		t.Fatal("a queued image was drawn after its view closed")
	}
}

func TestKittyImageChunking(t *testing.T) {
	data := bytes.Repeat([]byte("test"), 1800)
	var out bytes.Buffer
	writeKittyImage(&out, 5, pageImage{cols: 8, rows: 4}, data)
	commands := strings.Split(strings.TrimSuffix(out.String(), "\x1b\\"), "\x1b\\")
	if len(commands) != 3 {
		t.Fatalf("chunks = %d, want 3", len(commands))
	}
	var decoded []byte
	for i, cmd := range commands {
		head, payload, ok := strings.Cut(cmd, ";")
		if !ok || len(payload) > 4096 {
			t.Fatalf("invalid chunk %d, length %d", i, len(payload))
		}
		switch i {
		case 0:
			if !strings.HasSuffix(head, ",m=1") {
				t.Fatal("first chunk does not continue")
			}
		case 1:
			if head != "\x1b_Gm=1" {
				t.Fatalf("invalid continuation header %q", head)
			}
		case 2:
			if head != "\x1b_Gm=0" {
				t.Fatalf("invalid final header %q", head)
			}
		}
		chunk, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			t.Fatal(err)
		}
		decoded = append(decoded, chunk...)
	}
	if !bytes.Equal(data, decoded) {
		t.Fatal("chunking changed the payload")
	}
}
