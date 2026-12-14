package tui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func (r *reader) progressFraction(position int) float64 {
	if r.textLength == 0 {
		return 0
	}
	return float64(min(max(0, position), r.textLength)) / float64(r.textLength)
}

func (r *reader) readingFraction(page, position int) float64 {
	if page > 0 && r.totalPages > 0 && page >= r.totalPages-max(1, r.visible)+1 {
		return 1
	}
	// A book can have pages with only illustrations after the last text offset.
	return min(r.progressFraction(position), 0.9999)
}

func progressPercent(fraction float64) float64 {
	return math.Round(fraction*10000) / 100
}

func progressColors(theme Theme) [4]int {
	background := xtermPalette[max(0, int(theme.Background)-1)]
	text := xtermPalette[max(0, int(theme.PageText)-1)]
	var colors [4]int
	for i, opacity := range [...]int{29, 48, 73, 90} {
		var shade xtermRGB
		for channel := range shade {
			shade[channel] = (background[channel]*(100-opacity) + text[channel]*opacity) / 100
		}
		colors[i] = nearestXtermColor(shade)
	}
	return colors
}

func (r *reader) progressLine(width int, theme Theme) string {
	if r.totalPages == 0 || width <= 0 {
		return ""
	}
	fraction := r.readingFraction(r.currentPage, r.position.Offset)
	total := strconv.Itoa(r.totalPages)
	label := fmt.Sprintf("[%6.2f%% %*d/%s]", progressPercent(fraction), len(total), r.currentPage, total)
	if len(label) > width {
		label = ""
	} else if len(label) == width {
		return label
	}
	barWidth := width
	if label != "" {
		barWidth -= len(label)
		if barWidth > 1 {
			barWidth--
			label = " " + label
		}
	}

	completed := int(fraction * float64(barWidth))
	chapters := make([]bool, barWidth)
	for _, chapter := range r.chapters {
		column := int(r.progressFraction(chapter.offset) * float64(barWidth))
		chapters[min(column, barWidth-1)] = true
	}
	colors := progressColors(theme)
	var line strings.Builder
	previousColor := -1
	for column, chapter := range chapters {
		shade := 0
		if column < completed {
			shade = 2
		}
		if chapter {
			shade++
		}
		color := colors[shade]
		if color != previousColor {
			fmt.Fprintf(&line, "\x1b[38;5;%dm", color)
			previousColor = color
		}
		line.WriteRune('⣿')
	}
	line.WriteString("\x1b[0m")
	line.WriteString(label)
	return line.String()
}
