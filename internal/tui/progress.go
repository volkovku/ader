package tui

import "ader/internal/tui/reader"

func (r *terminalView) progressLine(width int, theme Theme) string {
	offsets := make([]int, len(r.chapters))
	for i, chapter := range r.chapters {
		offsets[i] = chapter.Offset
	}
	return r.Reader.ProgressLine(width, theme, offsets)
}

var progressColors = reader.ProgressColors
