package reader

import (
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/tts"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

func TestNarrationHighlightProjectsWrappedTextAndChapterMarks(t *testing.T) {
	span := tts.Span{Start: len("First. "), End: len("First. Spoken now.")}
	wrapped := Wrap([]SourceLine{{Text: "First. Spoken now. Next."}}, 9, 0, 0, ui.Theme{})
	var got strings.Builder
	for _, row := range wrapped {
		for _, style := range row.SpeechStyles(span, gocui.AttrReverse) {
			got.WriteString(row.Text[style.Start:style.End])
		}
	}
	if got.String() != "Spokennow." {
		t.Fatalf("highlight across a line break = %q", got.String())
	}

	source := []SourceLine{{Text: "Ранее. Слышно. Потом.", Chapter: true}}
	lines, _ := WrapChapter(source, 64, 0, ui.ChapterStyle{Uppercase: true, Prefix: "• ", Suffix: " •"})
	span = tts.Span{Start: len("Ранее. "), End: len("Ранее. Слышно.")}
	got.Reset()
	for _, style := range lines[0].SpeechStyles(span, gocui.AttrReverse) {
		got.WriteString(lines[0].Text[style.Start:style.End])
	}
	if got.String() != "СЛЫШНО." {
		t.Fatalf("highlight in decorated chapter heading = %q", got.String())
	}
}

func TestNarrationHighlightSkipsScriptDelimiters(t *testing.T) {
	var source sourceText
	for _, run := range []book.Inline{{Text: "H"}, {Kind: book.Subscript}, {Text: "2"}, {Kind: book.ScriptEnd}, {Text: "O. Next."}} {
		source.write(run)
	}
	rows := Wrap([]SourceLine{{Text: source.text.String(), Insertions: source.logicalInsertions()}}, 40, 0, 0, ui.Theme{})
	var got strings.Builder
	for _, style := range rows[0].SpeechStyles(tts.Span{Start: 1, End: len("H2O.")}, gocui.AttrReverse) {
		got.WriteString(rows[0].Text[style.Start:style.End])
	}
	if got.String() != "2O." {
		t.Fatalf("highlight with inserted script delimiters = %q", got.String())
	}
}

func TestNarrationHighlightFillsExtraSpacesWithinPhrase(t *testing.T) {
	const spoken = "Two words."
	const displayed = "  Two  words.  Next."
	for _, test := range []struct {
		name string
		row  SourceLine
	}{
		{"preserved spaces", SourceLine{Text: "Two  words. Next.", Insertions: []TextInsertion{{start: 4, end: 5, total: 1}}}},
		{"justified spaces", SourceLine{Text: "Two words. Next."}},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := Wrap([]SourceLine{test.row}, 40, 0, 0, ui.Theme{})[0]
			got := StyledLine(displayed, row, gocui.ColorDefault, gocui.ColorWhite, row.SpeechStyles(tts.Span{End: len(spoken)}, gocui.AttrReverse))
			want := "  " + ui.AnsiText("Two  words.", gocui.ColorWhite|gocui.AttrReverse) + "  Next."
			if got != want {
				t.Fatalf("rendered highlights = %q, want %q", got, want)
			}
		})
	}
}
