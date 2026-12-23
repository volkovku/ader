package ui

import (
	"fmt"
	"strings"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

// paneTextWidth measures text with the same cell layout as paneCells.
func PaneTextWidth(text string) int {
	width := 0
	for _, ch := range text {
		width++
		if ch >= 0x80 && runewidth.RuneWidth(ch) == 2 {
			width++
		}
	}
	return width
}

// gocui advances one cell per rune. Leave the extra cell that termbox skips
// when it paints a wide character so the following text stays visible.
func PaneCells(text string) string {
	var cells strings.Builder
	for _, ch := range text {
		cells.WriteRune(ch)
		if runewidth.RuneWidth(ch) == 2 {
			cells.WriteByte(' ')
		}
	}
	return cells.String()
}
func AnsiText(text string, color gocui.Attribute) string {
	if text == "" || color == gocui.ColorDefault {
		return text
	}
	attrs := color & (gocui.AttrBold | gocui.AttrItalic | gocui.AttrUnderline | gocui.AttrReverse)
	var params string
	if base := color &^ attrs; base != gocui.ColorDefault {
		params = fmt.Sprintf("38;5;%d", base-1)
	}
	if attrs&gocui.AttrBold != 0 {
		params += ";1"
	}
	if attrs&gocui.AttrItalic != 0 {
		params += ";3"
	}
	if attrs&gocui.AttrUnderline != 0 {
		params += ";4"
	}
	if attrs&gocui.AttrReverse != 0 {
		params += ";7"
	}
	return "\x1b[" + strings.TrimPrefix(params, ";") + "m" + text + "\x1b[0m"
}
