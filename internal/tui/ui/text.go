package ui

import (
	"strings"
	"unicode"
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
