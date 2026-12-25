package booksearch

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"ader/internal/history"
)

// Keep escapes, quoted literals, POSIX classes and bracket ranges intact.
// The original expression is validated before expanding equivalent letters.
var token = regexp.MustCompile(`(?s)\\Q(?:.*?\\E|.*$)|\\x\{[[:xdigit:]]+\}|\\.|[\x{415}\x{401}\x{435}\x{451}]|\[\^?\]?(?:\\.|\[:\^?[[:alpha:]]+:\]|[^\]\\])*\]`)

func compile(query string) (*regexp.Regexp, error) {
	pattern, err := regexp.Compile("(?i)" + query)
	if err != nil {
		return nil, err
	}
	expanded := token.ReplaceAllStringFunc(query, func(part string) string {
		switch {
		case strings.HasPrefix(part, "["):
			return expandClass(part)
		case strings.HasPrefix(part, `\Q`):
			quoted := strings.TrimSuffix(part[2:], `\E`)
			var text strings.Builder
			for _, ch := range quoted {
				text.WriteString(expandLetter(regexp.QuoteMeta(string(ch))))
			}
			return text.String()
		case strings.HasPrefix(part, `\x{`):
			switch strings.TrimLeft(part[3:len(part)-1], "0") {
			case "401", "415":
				return "[ЕЁ]"
			case "451", "435":
				return "[её]"
			}
		}
		return expandLetter(part)
	})
	if expanded == query {
		return pattern, nil
	}
	return regexp.Compile("(?i)" + expanded)
}

func expandLetter(part string) string {
	switch part {
	case "Е", "Ё":
		return "[ЕЁ]"
	case "е", "ё":
		return "[её]"
	}
	return part
}

func expandClass(part string) string {
	class, err := regexp.Compile(part)
	if err != nil {
		return part
	}
	negative := strings.HasPrefix(part, "[^")
	var extra strings.Builder
	for _, pair := range [][2]string{{"е", "ё"}, {"Е", "Ё"}} {
		a, b := class.MatchString(pair[0]), class.MatchString(pair[1])
		if a != b {
			if a == negative {
				extra.WriteString(pair[0])
			} else {
				extra.WriteString(pair[1])
			}
		}
	}
	if extra.Len() == 0 {
		return part
	}
	// Prefix the additions so every original range and its endpoints stay
	// together, even when the last character is a hyphen. Escape a leading
	// closing bracket or hyphen before moving it away from that first spot.
	start := 1
	if negative {
		start++
	}
	body := part[start:]
	if strings.HasPrefix(body, "]") || strings.HasPrefix(body, "-") {
		body = "\\" + body
	}
	return part[:start] + extra.String() + body
}

// Start each subsequent search one rune before the previous match's end.
// Consuming that rune preserves the context of anchors and word boundaries.
func findMatches(ctx context.Context, pattern *regexp.Regexp, text string) matches {
	var results matches
	var following *regexp.Regexp
	offset := 0
	for ctx.Err() == nil {
		hit := pattern.FindStringIndex(text[offset:])
		if hit == nil {
			break
		}
		start, end := offset+hit[0], offset+hit[1]
		if following != nil {
			_, size := utf8.DecodeRuneInString(text[start:])
			start += size
		}
		if strings.TrimSpace(text[start:end]) != "" {
			results.add(history.Bookmark{Start: start, End: end})
		}
		if end == len(text) {
			break
		}
		if start == end {
			_, size := utf8.DecodeRuneInString(text[end:])
			end += size
		}
		if following == nil {
			var err error
			following, err = regexp.Compile("(?s:.)(?:" + pattern.String() + ")")
			if err != nil {
				break
			}
			pattern = following
		}
		_, size := utf8.DecodeLastRuneInString(text[:end])
		offset = end - size
	}
	return results
}
