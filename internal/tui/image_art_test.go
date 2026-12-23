package tui

import (
	"ader/internal/tui/reader"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
)

func TestImageArtUsesBothHalvesAndPageBackground(t *testing.T) {
	pixels := image.NewNRGBA(image.Rect(8, 4, 11, 6))
	pixels.SetNRGBA(8, 4, color.NRGBA{R: 255, A: 255})
	pixels.SetNRGBA(8, 5, color.NRGBA{B: 255, A: 255})
	pixels.SetNRGBA(9, 5, color.NRGBA{G: 255, A: 255})
	pixels.SetNRGBA(10, 4, color.NRGBA{A: 128})
	art := ImageArtRows(pixels, 3, 1, XtermRGB{255, 255, 255})
	want := "\x1b[38;5;196m\x1b[48;5;21m▀\x1b[38;5;46m\x1b[49m▄\x1b[38;5;244m▀\x1b[0m"
	if !slices.Equal(art, []string{want}) {
		t.Fatalf("art = %q, want %q", art, want)
	}
}

func TestImageArtSamplesAcrossSourceArea(t *testing.T) {
	pixels := image.NewGray(image.Rect(0, 0, 4, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 4; x += 2 {
			pixels.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	if got := ImageArtRows(pixels, 1, 1, XtermRGB{}); !slices.Equal(got, []string{"\x1b[48;5;244m \x1b[0m"}) {
		t.Fatalf("downscaled art = %q", got)
	}
}

func TestTerminalArtSharesImagePagination(t *testing.T) {
	pixels := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	pixels.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	var data bytes.Buffer
	if err := png.Encode(&data, pixels); err != nil {
		t.Fatal(err)
	}
	b := book.Book{Title: "Title", CoverID: "cover", Resources: map[string]book.Resource{"cover": {Data: data.Bytes()}}}
	r := AppPresenter{Reader: Reader{SourceLines: ReadingLines(&b), Images: ReadImageSizes(b.Resources)}}
	r.Paginate(16, 5, 1, Theme{})
	fallback := terminalForTest(&r).pageText(1, 16)
	if !strings.HasPrefix(fallback, "    \x1b[48;5;196m") || !strings.HasSuffix(fallback, "Title") {
		t.Fatalf("missing centered image or title: %q", fallback)
	}
	native := AppPresenter{Reader: Reader{SourceLines: r.SourceLines, Images: r.Images}}
	nativeView := &terminalView{AppPresenter: &native, readerView: reader.ReaderView{Graphics: &TerminalGraphics{}}}
	native.Paginate(16, 5, 1, Theme{})
	if !reflect.DeepEqual(r.Lines, native.Lines) || !slices.Equal(r.PageStarts, native.PageStarts) {
		t.Fatal("image rendering mode changed page boundaries")
	}
	r.opener.Active = true
	if got := terminalForTest(&r).pageText(1, 16); got != nativeView.pageText(1, 16) {
		t.Fatalf("opening a dialog did not hide the image: %q", got)
	}
}
