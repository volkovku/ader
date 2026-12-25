package ui

import (
	"github.com/jroimartin/gocui"
	"github.com/rivo/uniseg"
)

// InputBackground shades the active field using the current theme.
func InputBackground(foreground, background gocui.Attribute) gocui.Attribute {
	if foreground >= 1 && foreground <= 256 && background >= 1 && background <= 256 {
		fg := XtermPalette[foreground-1]
		bg := XtermPalette[background-1]
		var shade XtermRGB
		for channel := range shade {
			shade[channel] = (4*bg[channel] + fg[channel]) / 5
		}
		color := NearestXtermColor(shade)
		if XtermPalette[color] != bg {
			return gocui.Attribute(color + 1)
		}
	}
	const fallback = 239 + 1
	if background == fallback {
		return 237 + 1
	}
	return fallback
}

// VisibleField fits an editable value and returns the caret in pane cells.
func VisibleField(value string, caret, width int) (string, int) {
	// Leave room for a wide character between the two overflow markers.
	const wideCharacterCells = 2
	leading, trailing := "…", "…"
	if width < PaneTextWidth(leading)+PaneTextWidth(trailing)+wideCharacterCells {
		leading, trailing = "<", ">"
	}
	left := value[:caret]
	start := 0
	remaining := PaneTextWidth(left)
	if remaining >= width {
		clusters := uniseg.NewGraphemes(left)
		for clusters.Next() {
			_, start = clusters.Positions()
			remaining -= PaneTextWidth(clusters.Str())
			if remaining+PaneTextWidth(leading) < width {
				break
			}
		}
	}
	prefix := ""
	if start > 0 {
		prefix = leading
	}
	visible := prefix + value[start:]
	return TruncatePaneText(visible, width, trailing), PaneTextWidth(prefix + left[start:])
}

// GraphemeNeighbors returns the adjacent byte offsets for a caret.
func GraphemeNeighbors(text string, caret int) (int, int) {
	left, right := caret, caret
	clusters := uniseg.NewGraphemes(text)
	for clusters.Next() {
		start, end := clusters.Positions()
		if end == caret {
			left = start
		}
		if start == caret {
			right = end
			break
		}
	}
	return left, right
}
