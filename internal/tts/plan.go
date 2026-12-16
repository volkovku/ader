// Package tts prepares logical book text for a speech synthesis engine.
package tts

import (
	"strings"
	"unicode"

	"ader/internal/book"
	"golang.org/x/text/language"
)

type Plan struct {
	Version   int        `json:"version"`
	Language  string     `json:"language,omitempty"`
	Sentences []Sentence `json:"sentences"`
}

// Span is a half-open UTF-8 byte range.
type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type Source struct {
	Block []int `json:"block"`
	Span
}

type Sentence struct {
	Text    string   `json:"text"`
	Source  Source   `json:"source"`
	Phrases []Phrase `json:"phrases"`
	Stress  []Stress `json:"stress,omitempty"`
}

// Phrase spans and pause offsets refer to Sentence.Text.
type Phrase struct {
	Span
	Intonation   string  `json:"intonation"`
	RatePercent  int     `json:"rate_percent"`
	PauseAfterMS int     `json:"pause_after_ms"`
	Pauses       []Pause `json:"pauses,omitempty"`
}

type Pause struct {
	Offset     int    `json:"offset"`
	MS         int    `json:"ms"`
	Intonation string `json:"intonation,omitempty"` // Contour of the clause before the pause.
}

type Options struct {
	// Language overrides the book's language selection. Use "und" when the
	// caller has already examined the book and its language is unknown.
	Language string
	Lexicon  Lexicon
	// ResolveStress can supply the byte offset of the stressed vowel in a
	// Russian word, using the entire sentence as context.
	ResolveStress func(sentence string, word Span) (offset int, ok bool)
}

// Build prepares a book independently of the reader's screen layout.
func Build(b *book.Book, options Options) Plan {
	plan := Plan{Version: 1, Sentences: []Sentence{}}
	if b == nil {
		return plan
	}
	plan.Language = options.Language
	if plan.Language == "" {
		plan.Language = BookLanguage(b)
	}
	tag, _ := language.Parse(plan.Language)
	base, confidence := tag.Base()
	russian := confidence != language.No && base.String() == "ru"
	var visit func([]book.Block, []int)
	visit = func(blocks []book.Block, parent []int) {
		for i, block := range blocks {
			path := append(append([]int(nil), parent...), i)
			text := flatten(block.Inlines)
			heading := block.Kind == book.Heading
			separateLines := heading || block.Kind == book.Verse || block.Kind == book.Preformatted
			spans := sentenceSpans(text, separateLines)
			for j, span := range spans {
				sentence := text[span.Start:span.End]
				boundary := j == len(spans)-1
				if !boundary && separateLines {
					boundary = strings.Contains(text[span.End:spans[j+1].Start], "\n")
				}
				plan.Sentences = append(plan.Sentences, Sentence{
					Text: sentence, Source: Source{Block: path, Span: span},
					Phrases: makePhrases(sentence, heading, boundary),
					Stress:  markStress(sentence, russian, options),
				})
			}
			visit(block.Children, path)
		}
	}
	visit(b.Contents, nil)
	return plan
}

func flatten(runs []book.Inline) string {
	var text strings.Builder
	for _, run := range runs {
		switch run.Kind {
		case book.Text:
			text.WriteString(run.Text)
		case book.LineBreak:
			text.WriteByte('\n')
		case book.Image:
			if strings.TrimSpace(run.Text) != "" {
				text.WriteByte(' ')
				text.WriteString(run.Text)
				text.WriteByte(' ')
			}
		}
	}
	return text.String()
}

func trimSpan(text string, span Span) Span {
	slice := text[span.Start:span.End]
	left := strings.TrimLeftFunc(slice, unicode.IsSpace)
	span.Start += len(slice) - len(left)
	span.End = span.Start + len(strings.TrimRightFunc(left, unicode.IsSpace))
	return span
}
