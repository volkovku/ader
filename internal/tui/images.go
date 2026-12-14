package tui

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
)

type bookImage struct {
	data []byte
	size image.Config
}

type bookImages map[string]bookImage

func readImageSizes(resources map[string]book.Resource) bookImages {
	images := make(bookImages)
	for id, resource := range resources {
		config, _, err := image.DecodeConfig(bytes.NewReader(resource.Data))
		const maxPixels = 24_000_000
		const maxDimension = 16_384
		if err == nil && config.Width > 0 && config.Height > 0 &&
			max(config.Width, config.Height) <= maxDimension && config.Width <= maxPixels/config.Height {
			images[id] = bookImage{data: resource.Data, size: config}
		}
	}
	return images
}

type pageImage struct {
	id         string
	cols, rows int
}

func (images bookImages) layout(source []sourceLine, wrapped []line, width, height int, chapter ChapterStyle) []line {
	if len(images) == 0 {
		return wrapped
	}
	var result []line
	index, offset := 0, 0
	for _, row := range source {
		if len(row.images) != 0 {
			before := index
			for index < len(wrapped) && wrapped[index].offset < offset && !wrapped[index].separator {
				result = append(result, wrapped[index])
				index++
			}
			// Use the source line separator, when available, as the image's reading position.
			anchor := max(0, offset-1)
			rowLimit := height
			if offset == 0 {
				// Keep the opening text on the cover page when there is room.
				rowLimit = max(1, (height-1)/len(row.images))
			}
			firstImage := true
			for i, id := range row.images {
				img, ok := images[id]
				if !ok {
					continue
				}
				if firstImage && index > before && wrapped[index-1] == (line{offset: anchor}) {
					// Reuse the separator row so a page starting at the image can resume here.
					for len(result) > 0 && result[len(result)-1] == (line{offset: anchor}) {
						result = result[:len(result)-1]
					}
				}
				firstImage = false
				// Estimate the rectangle for cells twice as tall as they are wide.
				ratio := 2 * float64(img.size.Width) / float64(img.size.Height)
				margin := 0
				if height >= 3 && !(i == 0 && row.startsWithCover) {
					margin = 1
				}
				limit := min(rowLimit, chapterImageLimit(result, height, 1+2*margin, chapter))
				rows := max(1, min(limit-2*margin, int(math.Ceil(float64(width)/ratio))))
				cols := max(1, min(width, int(math.Ceil(float64(rows)*ratio))))
				start := len(result)
				if margin != 0 {
					result = append(result, line{offset: anchor})
				}
				result = append(result, line{offset: anchor, image: pageImage{id: id, cols: cols, rows: rows}})
				for n := 1; n < rows; n++ {
					result = append(result, line{offset: anchor})
				}
				if margin != 0 {
					result = append(result, line{offset: anchor})
				}
				result[start].imageBlockRows = len(result) - start
			}
		}
		if row.separator {
			for index < len(wrapped) {
				current := wrapped[index]
				result = append(result, current)
				index++
				if current.separator {
					break
				}
			}
		}
		offset += row.span()
	}
	return append(result, wrapped[index:]...)
}

// Size the first illustration to fit with its heading on a fresh page.
func chapterImageLimit(lines []line, height, minBlock int, style ChapterStyle) int {
	for i := len(lines) - 1; i >= 0; i-- {
		row := lines[i]
		if row.chapterStart {
			available := height - (len(lines) - i)
			if available >= minBlock {
				margins := max(0, style.SpaceAbove) + max(0, style.SpaceBelow)
				return max(minBlock, available-margins)
			}
			break
		}
		if row.imageBlockRows > 0 || (!row.chapter && row.text != "") {
			break
		}
	}
	return height
}

type imagePlacement struct {
	pageImage
	x, y int
}

func (r *reader) pageImages(placements []imagePlacement, page, x, y, width int) []imagePlacement {
	if page >= 1 && page <= r.totalPages {
		for i, row := range r.lines[r.pageStarts[page-1]:r.pageStarts[page]] {
			if row.image.rows != 0 {
				placements = append(placements, imagePlacement{row.image, x + (width-row.image.cols)/2, y + i})
			}
		}
	}
	return placements
}

type terminalGraphics struct {
	out             io.Writer
	bookPath        string
	width, height   int
	placements      []imagePlacement
	firstID, nextID uint32
	revision        uint64
}

func supportsKittyGraphics(getenv func(string) string) bool {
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

func (g *terminalGraphics) clear() {
	g.revision++
	var out bytes.Buffer
	for id := g.firstID; id != g.nextID; id++ {
		fmt.Fprintf(&out, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
	}
	if out.Len() != 0 {
		out.WriteTo(g.out)
	}
	g.firstID = g.nextID
	g.placements = nil
}

func (g *terminalGraphics) show(path string, width, height int, placements []imagePlacement, images bookImages, afterFlush func(func())) {
	if g.bookPath == path && g.width == width && g.height == height && slices.Equal(placements, g.placements) {
		return
	}
	g.clear()
	g.bookPath, g.width, g.height = path, width, height
	g.placements = placements
	if len(placements) == 0 {
		return
	}
	revision := g.revision
	afterFlush(func() {
		if g.revision == revision {
			g.draw(placements, images)
		}
	})
}

func (g *terminalGraphics) draw(placements []imagePlacement, images bookImages) {
	if g.nextID == 0 {
		g.firstID = rand.Uint32()>>1 + 1
		g.nextID = g.firstID
	}
	cache := make(map[string][]byte)
	for _, p := range placements {
		data, ok := cache[p.id]
		if !ok {
			data = images[p.id].png()
			cache[p.id] = data
		}
		if len(data) == 0 {
			continue
		}
		var out bytes.Buffer
		fmt.Fprintf(&out, "\x1b7\x1b[%d;%dH", p.y+1, p.x+1)
		writeKittyImage(&out, g.nextID, p.pageImage, data)
		out.WriteString("\x1b8")
		g.nextID++
		out.WriteTo(g.out)
	}
}

func writeKittyImage(out *bytes.Buffer, id uint32, placement pageImage, pngData []byte) {
	// A 3072-byte slice encodes to 4096 base64 bytes, the protocol limit.
	const chunk = 3072
	var encoded [4096]byte
	for start := 0; start < len(pngData); start += chunk {
		end := min(start+chunk, len(pngData))
		out.WriteString("\x1b_G")
		if start == 0 {
			fmt.Fprintf(out, "a=T,t=d,f=100,i=%d,c=%d,r=%d,C=1,q=2,", id, placement.cols, placement.rows)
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

func (img bookImage) png() []byte {
	pixels, format, err := image.Decode(bytes.NewReader(img.data))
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
		return img.data
	}
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&out, pixels); err != nil {
		return nil
	}
	return out.Bytes()
}

func openGraphicsTTY() *os.File {
	if supportsKittyGraphics(os.Getenv) {
		// termbox also writes directly to the controlling terminal.
		tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
		if err == nil {
			return tty
		}
	}
	return nil
}
