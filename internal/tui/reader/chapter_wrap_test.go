package reader

import (
	"ader/internal/tui/ui"
	"slices"
	"testing"
)

func TestChapterTitleWrapping(t *testing.T) {
	style := ui.ChapterStyle{Prefix: "[", Suffix: "]"}
	for _, tc := range []struct {
		name   string
		source []SourceLine
		width  int
		want   []string
	}{
		{"join source lines", []SourceLine{{Text: "2"}, {Text: "Питер"}}, 20, []string{"[2 Питер]"}},
		{"balance at word boundaries", []SourceLine{{Text: "alpha beta gamma delta"}}, 22, []string{"alpha beta", "gamma delta"}},
		{"keep minimum line count", []SourceLine{{Text: "alpha beta gamma delta"}}, 28, []string{"alpha beta", "gamma delta"}},
		{"split oversized word", []SourceLine{{Text: "abcdefghijklm"}}, 12, []string{"abcdefg", "hijklm"}},
		{"measure wide characters in cells", []SourceLine{{Text: "世界你好啊"}}, 9, []string{"世界你", "好啊"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines, _ := WrapChapter(tc.source, tc.width, 0, style)
			var got []string
			for _, line := range lines {
				got = append(got, line.Text)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("wrapped title = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestChapterOffsetsAcrossSourceLines(t *testing.T) {
	source := []SourceLine{
		{Text: "Intro"},
		{Text: "ſиний", Chapter: true, ChapterStart: true},
		{Text: "цвет", Chapter: true, ChapterEnd: true},
		{Text: "Body"},
	}
	lines := Wrap(source, 7, 0, 0, ui.Theme{Chapter: ui.ChapterStyle{Uppercase: true}})
	want := []int{0, len("Intro\n"), len("Intro\nſиний\n"), len("Intro\nſиний\nцвет\n")}
	var offsets []int
	for _, line := range lines {
		offsets = append(offsets, line.Offset)
	}
	if !slices.Equal(offsets, want) {
		t.Fatalf("offsets = %v, want %v", offsets, want)
	}
}
