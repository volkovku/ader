package ui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/mattn/go-runewidth"
	"golang.org/x/text/unicode/norm"
)

func BookLabel(author, title, filename string) string {
	title = strings.TrimSpace(SanitizeText(title))
	if title == "" {
		title = SanitizeText(filename)
	}
	author = strings.TrimSpace(SanitizeText(author))
	if author == "" {
		return title
	}
	return author + " · " + title
}

func SanitizeText(text string) string {
	return strings.Map(func(ch rune) rune {
		if unicode.IsControl(ch) {
			return ' '
		}
		return ch
	}, text)
}

// A zero-advance rune occupies a gocui cell but can shift the terminal frame.
// Compose accents for display and make any remaining marks or controls visible.
func DisplayText(text string) string {
	var label strings.Builder
	for _, ch := range norm.NFC.String(text) {
		if unicode.IsMark(ch) || unicode.Is(unicode.Cf, ch) || runewidth.RuneWidth(ch) == 0 {
			fmt.Fprintf(&label, "<%U>", ch)
		} else {
			label.WriteRune(ch)
		}
	}
	return label.String()
}
