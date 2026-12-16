package tts

import (
	"strings"
	"unicode"

	"ader/internal/book"
	"golang.org/x/text/language"
)

// BookLanguage prefers the declared language and otherwise samples the opening
// text. Script detection is a fallback for untagged Russian and English books.
func BookLanguage(b *book.Book) string {
	if b == nil {
		return ""
	}
	tag, err := language.Parse(strings.TrimSpace(b.Language))
	if base, _, _ := tag.Raw(); err == nil && base.String() != "und" {
		return tag.String()
	}
	const sampleLetters = 2048
	var latin, cyrillic, other int
	var ukrainian, belarusian bool
	var visit func([]book.Block)
	visit = func(blocks []book.Block) {
		for _, block := range blocks {
			for _, run := range block.Inlines {
				if run.Kind != book.Text {
					continue
				}
				for _, r := range run.Text {
					if latin+cyrillic+other >= sampleLetters {
						return
					}
					switch {
					case unicode.Is(unicode.Cyrillic, r):
						cyrillic++
						ukrainian = ukrainian || strings.ContainsRune("єЄїЇґҐ", r)
						belarusian = belarusian || r == 'ў' || r == 'Ў'
					case unicode.Is(unicode.Latin, r):
						latin++
					case unicode.IsLetter(r):
						other++
					}
				}
			}
			visit(block.Children)
			if latin+cyrillic+other >= sampleLetters {
				return
			}
		}
	}
	visit(b.Contents)
	switch {
	case cyrillic > latin+other:
		if ukrainian {
			return "uk"
		}
		if belarusian {
			return "be"
		}
		return "ru"
	case latin > cyrillic+other:
		return "en"
	default:
		return ""
	}
}
