package tui

import (
	"bytes"
	"fmt"
	"image"
	"strings"
)

const defaultImageColor = -1

type imageColor [3]int

// The fixed portion of the xterm-256 palette. The first 16 slots can be
// customized by the terminal, so image pixels use the cube and grayscale ramp.
var imagePalette = func() [256]imageColor {
	var colors [256]imageColor
	levels := [...]int{0, 95, 135, 175, 215, 255}
	for i := 16; i < 232; i++ {
		n := i - 16
		colors[i] = imageColor{levels[n/36], levels[n/6%6], levels[n%6]}
	}
	for i := 232; i < len(colors); i++ {
		v := 8 + (i-232)*10
		colors[i] = imageColor{v, v, v}
	}
	return colors
}()

func (r *reader) renderImageArt(placement pageImage) []string {
	if rows, ok := r.imageArt[placement]; ok {
		return rows
	}
	var rows []string
	pixels, _, err := image.Decode(bytes.NewReader(r.images[placement.id].data))
	if err == nil {
		bg := imagePalette[max(0, int(r.imageBackground)-1)]
		rows = imageArtRows(pixels, placement.cols, placement.rows, bg)
	}
	if r.imageArt == nil {
		r.imageArt = make(map[pageImage][]string)
	}
	r.imageArt[placement] = rows
	return rows
}

func imageArtRows(pixels image.Image, cols, rows int, background imageColor) []string {
	bounds := pixels.Bounds()
	art := make([]string, rows)
	for y := range art {
		var row strings.Builder
		fg, bg := defaultImageColor, defaultImageColor
		for x := 0; x < cols; x++ {
			upper := sampleImageColor(pixels, bounds, x, 2*y, cols, 2*rows, background)
			lower := sampleImageColor(pixels, bounds, x, 2*y+1, cols, 2*rows, background)
			ch := '▀'
			switch {
			case upper == lower:
				ch, upper = ' ', defaultImageColor
			case upper == defaultImageColor:
				ch, upper, lower = '▄', lower, upper
			}
			if fg != upper {
				writeImageColor(&row, 38, upper)
				fg = upper
			}
			if bg != lower {
				writeImageColor(&row, 48, lower)
				bg = lower
			}
			row.WriteRune(ch)
		}
		if fg != defaultImageColor || bg != defaultImageColor {
			row.WriteString("\x1b[0m")
		}
		art[y] = row.String()
	}
	return art
}

func writeImageColor(row *strings.Builder, channel, color int) {
	if color == defaultImageColor {
		fmt.Fprintf(row, "\x1b[%dm", channel+1)
	} else {
		fmt.Fprintf(row, "\x1b[%d;5;%dm", channel, color)
	}
}

func sampleImageColor(pixels image.Image, bounds image.Rectangle, x, y, cols, rows int, bg imageColor) int {
	left, top := x*bounds.Dx()/cols, y*bounds.Dy()/rows
	width := max(1, (x+1)*bounds.Dx()/cols-left)
	height := max(1, (y+1)*bounds.Dy()/rows-top)
	// Average evenly spaced samples over the footprint of each half-cell.
	nx, ny := min(width, 8), min(height, 8)
	var sums [4]uint32
	for iy := 0; iy < ny; iy++ {
		sy := bounds.Min.Y + top + (2*iy+1)*height/(2*ny)
		for ix := 0; ix < nx; ix++ {
			sx := bounds.Min.X + left + (2*ix+1)*width/(2*nx)
			r, g, b, a := pixels.At(sx, sy).RGBA()
			sums[0] += r
			sums[1] += g
			sums[2] += b
			sums[3] += a
		}
	}
	if sums[3] == 0 {
		return defaultImageColor
	}
	n := int(nx * ny)
	uncovered := 65535*n - int(sums[3])
	var rgb imageColor
	for c := range rgb {
		rgb[c] = (int(sums[c]) + bg[c]*uncovered/255 + 128*n) / (257 * n)
	}
	return nearestImageColor(rgb)
}

func nearestImageColor(rgb imageColor) int {
	best, bestDistance := 16, 10*256*256
	for i := 16; i < len(imagePalette); i++ {
		p := imagePalette[i]
		r, g, b := rgb[0]-p[0], rgb[1]-p[1], rgb[2]-p[2]
		distance := 2*r*r + 4*g*g + 3*b*b
		if distance < bestDistance {
			best, bestDistance = i, distance
		}
	}
	return best
}
