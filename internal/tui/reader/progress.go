package reader

import (
	"ader/internal/tui/ui"
	"fmt"
	"math"
	"strconv"
	"strings"
)

func (r *ReaderPresenter) ProgressFraction(position int) float64 {
	if r.TextLength == 0 {
		return 0
	}
	return float64(min(max(0, position), r.TextLength)) / float64(r.TextLength)
}

func (r *ReaderPresenter) ReadingFraction(page, position int) float64 {
	if page > 0 && r.TotalPages > 0 && page >= r.TotalPages-max(1, r.Visible)+1 {
		return 1
	}
	// A book can have pages with only illustrations after the last text offset.
	return min(r.ProgressFraction(position), 0.9999)
}

func ProgressPercent(fraction float64) float64 {
	return math.Round(fraction*10000) / 100
}

func ProgressColors(theme ui.Theme) [4]int {
	background := ui.XtermPalette[max(0, int(theme.Background)-1)]
	text := ui.XtermPalette[max(0, int(theme.PageText)-1)]
	var colors [4]int
	for i, opacity := range [...]int{29, 48, 73, 90} {
		var shade ui.XtermRGB
		for channel := range shade {
			shade[channel] = (background[channel]*(100-opacity) + text[channel]*opacity) / 100
		}
		colors[i] = ui.NearestXtermColor(shade)
	}
	return colors
}

func (r *ReaderPresenter) ProgressLine(width int, theme ui.Theme, chapterOffsets []int) string {
	if r.TotalPages == 0 || width <= 0 {
		return ""
	}
	fraction := r.ReadingFraction(r.CurrentPage, r.Position.Offset)
	total := strconv.Itoa(r.TotalPages)
	label := fmt.Sprintf("[%6.2f%% %*d/%s]", ProgressPercent(fraction), len(total), r.CurrentPage, total)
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
	for _, offset := range chapterOffsets {
		column := int(r.ProgressFraction(offset) * float64(barWidth))
		chapters[min(column, barWidth-1)] = true
	}
	colors := ProgressColors(theme)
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
