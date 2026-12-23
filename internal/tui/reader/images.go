package reader

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"math/rand"
	"os"
	"slices"
	"strings"

	"ader/internal/book"
	"ader/internal/tui/ui"
)

type BookImage struct {
	Data []byte
	Size image.Config
}

type BookImages map[string]BookImage

func ReadImageSizes(resources map[string]book.Resource) BookImages {
	images := make(BookImages)
	for id, resource := range resources {
		config, _, err := image.DecodeConfig(bytes.NewReader(resource.Data))
		const maxPixels = 24_000_000
		const maxDimension = 16_384
		if err == nil && config.Width > 0 && config.Height > 0 &&
			max(config.Width, config.Height) <= maxDimension && config.Width <= maxPixels/config.Height {
			images[id] = BookImage{Data: resource.Data, Size: config}
		}
	}
	return images
}

type PageImage struct {
	ID         string
	Cols, Rows int
}

func (images BookImages) Layout(source []SourceLine, wrapped []Line, width, height int, chapter ui.ChapterStyle) []Line {
	if len(images) == 0 {
		return wrapped
	}
	var result []Line
	index, offset := 0, 0
	for _, row := range source {
		if len(row.Images) != 0 {
			before := index
			for index < len(wrapped) && wrapped[index].Offset < offset && !wrapped[index].Separator {
				result = append(result, wrapped[index])
				index++
			}
			// Use the source line separator, when available, as the image's reading position.
			anchor := max(0, offset-1)
			rowLimit := height
			if offset == 0 {
				// Keep the opening text on the cover page when there is room.
				rowLimit = max(1, (height-1)/len(row.Images))
			}
			firstImage := true
			for i, id := range row.Images {
				img, ok := images[id]
				if !ok {
					continue
				}
				if firstImage && index > before && wrapped[index-1] == (Line{Offset: anchor}) {
					// Reuse the separator row so a page starting at the image can resume here.
					for len(result) > 0 && result[len(result)-1] == (Line{Offset: anchor}) {
						result = result[:len(result)-1]
					}
				}
				firstImage = false
				// Estimate the rectangle for cells twice as tall as they are wide.
				ratio := 2 * float64(img.Size.Width) / float64(img.Size.Height)
				margin := 0
				if height >= 3 && !(i == 0 && row.StartsWithCover) {
					margin = 1
				}
				limit := min(rowLimit, chapterImageLimit(result, height, 1+2*margin, chapter))
				rows := max(1, min(limit-2*margin, int(math.Ceil(float64(width)/ratio))))
				cols := max(1, min(width, int(math.Ceil(float64(rows)*ratio))))
				start := len(result)
				if margin != 0 {
					result = append(result, Line{Offset: anchor})
				}
				result = append(result, Line{Offset: anchor, Image: PageImage{ID: id, Cols: cols, Rows: rows}})
				for n := 1; n < rows; n++ {
					result = append(result, Line{Offset: anchor})
				}
				if margin != 0 {
					result = append(result, Line{Offset: anchor})
				}
				result[start].ImageBlockRows = len(result) - start
			}
		}
		if row.Separator {
			for index < len(wrapped) {
				current := wrapped[index]
				result = append(result, current)
				index++
				if current.Separator {
					break
				}
			}
		}
		offset += row.Span()
	}
	return append(result, wrapped[index:]...)
}

// Size the first illustration to fit with its heading on a fresh page.
func chapterImageLimit(lines []Line, height, minBlock int, style ui.ChapterStyle) int {
	for i := len(lines) - 1; i >= 0; i-- {
		row := lines[i]
		if row.ChapterStart {
			available := height - (len(lines) - i)
			if available >= minBlock {
				margins := max(0, style.SpaceAbove) + max(0, style.SpaceBelow)
				return max(minBlock, available-margins)
			}
			break
		}
		if row.ImageBlockRows > 0 || (!row.Chapter && row.Text != "") {
			break
		}
	}
	return height
}

type ImagePlacement struct {
	PageImage
	X, Y int
}

type TerminalGraphics struct {
	Out             io.Writer
	BookPath        string
	Width, Height   int
	Placements      []ImagePlacement
	FirstID, NextID uint32
	Revision        uint64
}

func SupportsKittyGraphics(getenv func(string) string) bool {
	term := getenv("TERM")
	if getenv("TMUX") != "" || getenv("STY") != "" ||
		strings.HasPrefix(term, "screen") || strings.HasPrefix(term, "tmux") {
		return false
	}
	switch term {
	case "xterm-kitty", "xterm-ghostty", "wezterm":
		return true
	}
	switch getenv("TERM_PROGRAM") {
	case "ghostty", "WezTerm":
		return true
	}
	return getenv("KITTY_WINDOW_ID") != ""
}

func (g *TerminalGraphics) Clear() {
	g.Revision++
	var out bytes.Buffer
	for id := g.FirstID; id != g.NextID; id++ {
		fmt.Fprintf(&out, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
	}
	if out.Len() != 0 {
		out.WriteTo(g.Out)
	}
	g.FirstID = g.NextID
	g.Placements = nil
}

func (g *TerminalGraphics) Show(path string, width, height int, placements []ImagePlacement, images BookImages, afterFlush func(func())) {
	if g.BookPath == path && g.Width == width && g.Height == height && slices.Equal(placements, g.Placements) {
		return
	}
	g.Clear()
	g.BookPath, g.Width, g.Height = path, width, height
	g.Placements = placements
	if len(placements) == 0 {
		return
	}
	revision := g.Revision
	afterFlush(func() {
		if g.Revision == revision {
			g.Draw(placements, images)
		}
	})
}

func (g *TerminalGraphics) Draw(placements []ImagePlacement, images BookImages) {
	if g.NextID == 0 {
		g.FirstID = rand.Uint32()>>1 + 1
		g.NextID = g.FirstID
	}
	cache := make(map[string][]byte)
	for _, p := range placements {
		data, ok := cache[p.ID]
		if !ok {
			data = images[p.ID].Png()
			cache[p.ID] = data
		}
		if len(data) == 0 {
			continue
		}
		var out bytes.Buffer
		fmt.Fprintf(&out, "\x1b7\x1b[%d;%dH", p.Y+1, p.X+1)
		WriteKittyImage(&out, g.NextID, p.PageImage, data)
		out.WriteString("\x1b8")
		g.NextID++
		out.WriteTo(g.Out)
	}
}

func WriteKittyImage(out *bytes.Buffer, id uint32, placement PageImage, pngData []byte) {
	// A 3072-byte slice encodes to 4096 base64 bytes, the protocol limit.
	const chunk = 3072
	var encoded [4096]byte
	for start := 0; start < len(pngData); start += chunk {
		end := min(start+chunk, len(pngData))
		out.WriteString("\x1b_G")
		if start == 0 {
			fmt.Fprintf(out, "a=T,t=d,f=100,i=%d,c=%d,r=%d,C=1,q=2,", id, placement.Cols, placement.Rows)
		}
		if end < len(pngData) {
			out.WriteString("m=1;")
		} else {
			out.WriteString("m=0;")
		}
		n := base64.StdEncoding.EncodedLen(end - start)
		base64.StdEncoding.Encode(encoded[:n], pngData[start:end])
		out.Write(encoded[:n])
		out.WriteString("\x1b\\")
	}
}

func (img BookImage) Png() []byte {
	pixels, format, err := image.Decode(bytes.NewReader(img.Data))
	if err != nil {
		return nil
	}
	const maxSide = 1024
	size := pixels.Bounds().Size()
	if max(size.X, size.Y) > maxSide {
		width := max(1, size.X*maxSide/max(size.X, size.Y))
		height := max(1, size.Y*maxSide/max(size.X, size.Y))
		scaled := image.NewNRGBA(image.Rect(0, 0, width, height))
		origin := pixels.Bounds().Min
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				scaled.Set(x, y, pixels.At(origin.X+x*size.X/width, origin.Y+y*size.Y/height))
			}
		}
		pixels = scaled
	} else if format == "png" {
		return img.Data
	}
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&out, pixels); err != nil {
		return nil
	}
	return out.Bytes()
}

func OpenGraphicsTTY() *os.File {
	if SupportsKittyGraphics(os.Getenv) {
		// termbox also writes directly to the controlling terminal.
		tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
		if err == nil {
			return tty
		}
	}
	return nil
}
