package tts

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const phraseLimit = 200 // Code points, with an exception for an indivisible token.

func makePhrases(text string, heading, blockEnd bool) []Phrase {
	intonation, endPause := sentenceProsody(text)
	rate := 100
	if heading {
		rate = 92
	}
	if blockEnd {
		endPause = max(endPause, 420)
		if heading {
			endPause = 560
		}
	}
	var phrases []Phrase
	for start := 0; start < len(text); {
		end := start + phraseEnd(text[start:])
		span := trimSpan(text, Span{start, end})
		if span.Start == span.End {
			break
		}
		phrase := Phrase{Span: span, RatePercent: rate, Intonation: intonation, PauseAfterMS: endPause}
		if end < len(text) && strings.TrimSpace(text[end:]) != "" {
			phrase.Intonation = "continuation"
			phrase.PauseAfterMS = 90
			last, size := utf8.DecodeLastRuneInString(text[:span.End])
			phrase.PauseAfterMS = max(phrase.PauseAfterMS, clausePause(text, span.End-size, last))
		}
		for offset, r := range text[span.Start:span.End] {
			offset += span.Start
			after := offset + utf8.RuneLen(r)
			if ms := clausePause(text, offset, r); ms != 0 && after < span.End {
				pause := Pause{Offset: after, MS: ms}
				if (r == '—' || r == '–') && terminalBeforeDash(text[span.Start:offset]) {
					pause.Intonation, ms = sentenceProsody(text[span.Start:offset])
					pause.MS = max(pause.MS, ms)
				}
				phrase.Pauses = append(phrase.Pauses, pause)
			}
		}
		phrases = append(phrases, phrase)
		tail := text[end:]
		start = len(text) - len(strings.TrimLeftFunc(tail, unicode.IsSpace))
	}
	return phrases
}

func phraseEnd(text string) int {
	space, clause, count := 0, 0, 0
	for offset, r := range text {
		if count >= phraseLimit {
			switch {
			case clause != 0:
				return clause
			case unicode.IsSpace(r):
				return offset
			case space != 0:
				return space
			}
		}
		if unicode.IsSpace(r) {
			space = offset
		}
		if count >= phraseLimit/2 && count < phraseLimit && clausePause(text, offset, r) != 0 {
			clause = offset + utf8.RuneLen(r)
		}
		count++
	}
	return len(text)
}

func clausePause(text string, offset int, r rune) int {
	switch r {
	case '、', '，':
		return 100
	case '；', '：':
		return 160
	case ',', ';', ':', '—', '–':
		end := offset + utf8.RuneLen(r)
		next, _ := utf8.DecodeRuneInString(text[end:])
		if end < len(text) && !unicode.IsSpace(next) {
			return 0
		}
		if r == ',' {
			return 100
		}
		if r == '—' || r == '–' {
			before, _ := utf8.DecodeLastRuneInString(text[:offset])
			if !unicode.IsSpace(before) || strings.TrimSpace(text[:offset]) == "" {
				return 0
			}
		}
		return 160
	}
	return 0
}

func sentenceProsody(text string) (string, int) {
	var question, exclamation, period bool
	for len(text) > 0 {
		r, size := utf8.DecodeLastRuneInString(text)
		switch {
		case r == '?' || r == '？' || r == '؟':
			question = true
		case r == '!' || r == '！':
			exclamation = true
		case r == '…' || strings.HasSuffix(text, "..."):
			if !question && !exclamation {
				return "trailing", 380
			}
		case r == '.' || r == '。' || r == '．' || r == '।':
			period = true
		case strings.ContainsRune(closingMarks, r) || unicode.IsSpace(r):
		default:
			text = ""
			continue
		}
		text = text[:len(text)-size]
	}
	switch {
	case question:
		return "question", 290
	case exclamation:
		return "exclamation", 290
	case period:
		return "falling", 270
	default:
		return "level", 220
	}
}
