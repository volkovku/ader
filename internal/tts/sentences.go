package tts

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

const closingMarks = "\"'»”’›)]}）］】」』"

var sentenceScanText = strings.NewReplacer("\n", " ", "\r", " ", "…", "...")

// The right context distinguishes titles and reference prefixes from
// sentence-final abbreviations such as "руб." and "т. д.".
var abbreviationPrefixes = map[string]bool{
	"mr": true, "mrs": true, "ms": true, "dr": true, "prof": true, "st": true,
	"г": true, "ул": true, "им": true, "тов": true, "акад": true, "проф": true,
	"стр": true, "рис": true, "табл": true, "см": true, "напр": true,
}

func sentenceSpans(text string, separateLines bool) []Span {
	var spans []Span
	if !separateLines {
		return appendSentences(spans, text, 0)
	}
	start := 0
	for start < len(text) {
		line, rest, found := strings.Cut(text[start:], "\n")
		spans = appendSentences(spans, line, start)
		if !found {
			break
		}
		start = len(text) - len(rest)
	}
	return spans
}

func appendSentences(spans []Span, text string, base int) []Span {
	// These replacements preserve byte offsets while allowing a prose line
	// break to behave like whitespace and an ellipsis to be tested as dots.
	scanText := []byte(sentenceScanText.Replace(text))
	for i, r := range text {
		if r != '—' && r != '–' {
			continue
		}
		next, _ := utf8.DecodeRuneInString(strings.TrimLeftFunc(text[i+3:], unicode.IsSpace))
		if (unicode.IsUpper(next) || unicode.IsTitle(next)) && terminalBeforeDash(text[:i]) {
			copy(scanText[i:], "   ")
		}
	}
	remaining := string(scanText)
	start, state := 0, -1
	for remaining != "" {
		_, remaining, state = uniseg.FirstSentenceInString(remaining, state)
		end := len(text) - len(remaining)
		span := trimSpan(text, Span{start, end})
		last, size := utf8.DecodeLastRuneInString(text[span.Start:span.End])
		if (last == '—' || last == '–') && scanText[span.End-size] == ' ' {
			end = span.End - size
			span = trimSpan(text, Span{span.Start, end})
		}
		if span.Start == span.End || joinSentence(text[span.Start:span.End], text[end:]) {
			continue
		}
		spans = append(spans, Span{base + span.Start, base + span.End})
		start = end
	}
	return spans
}

func terminalBeforeDash(text string) bool {
	left := strings.TrimRightFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(closingMarks, r)
	})
	last, _ := utf8.DecodeLastRuneInString(left)
	return strings.ContainsRune(".?!…！？", last)
}

func joinSentence(left, right string) bool {
	right = strings.TrimLeftFunc(right, unicode.IsSpace)
	if right == "" {
		return false
	}
	next, size := utf8.DecodeRuneInString(right)
	if next == '—' || next == '–' {
		attribution := strings.TrimLeftFunc(right[size:], unicode.IsSpace)
		first, _ := utf8.DecodeRuneInString(attribution)
		if unicode.IsLower(first) {
			return true
		}
	}
	last := strings.TrimRightFunc(left, func(r rune) bool { return strings.ContainsRune(closingMarks, r) })
	if strings.HasSuffix(last, "…") || strings.HasSuffix(last, "...") {
		return unicode.IsLower(next)
	}
	if !strings.HasSuffix(last, ".") || (!unicode.IsUpper(next) && !unicode.IsTitle(next) && !unicode.IsDigit(next)) {
		return false
	}
	stem := strings.TrimSuffix(last, ".")
	start := strings.LastIndexFunc(stem, func(r rune) bool { return !unicode.IsLetter(r) })
	if start >= 0 {
		_, size := utf8.DecodeRuneInString(stem[start:])
		start += size
	} else {
		start = 0
	}
	word := stem[start:]
	if strings.EqualFold(word, "г") {
		prev, _ := utf8.DecodeLastRuneInString(strings.TrimSpace(stem[:start]))
		if unicode.IsDigit(prev) {
			return false
		}
	}
	initial, size := utf8.DecodeRuneInString(word)
	return abbreviationPrefixes[strings.ToLower(word)] || (size == len(word) && unicode.IsUpper(initial) && unicode.IsUpper(next))
}
