package tui

import (
	"slices"
	"testing"
)

func TestChapterTitleWrapping(t *testing.T) {
	style := ChapterStyle{Prefix: "[", Suffix: "]"}
	for _, tc := range []struct {
		name   string
		source []sourceLine
		width  int
		want   []string
	}{
		{"join source lines", []sourceLine{{text: "2"}, {text: "Питер"}}, 20, []string{"[2 Питер]"}},
		{"balance at word boundaries", []sourceLine{{text: "alpha beta gamma delta"}}, 22, []string{"alpha beta", "gamma delta"}},
		{"keep minimum line count", []sourceLine{{text: "alpha beta gamma delta"}}, 28, []string{"alpha beta", "gamma delta"}},
		{"split oversized word", []sourceLine{{text: "abcdefghijklm"}}, 12, []string{"abcdefg", "hijklm"}},
		{"measure wide characters in cells", []sourceLine{{text: "世界你好啊"}}, 9, []string{"世界你", "好啊"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines, _ := wrapChapter(tc.source, tc.width, 0, style)
			var got []string
			for _, line := range lines {
				got = append(got, line.text)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("wrapped title = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestChapterOffsetsAcrossSourceLines(t *testing.T) {
	source := []sourceLine{
		{text: "Intro"},
		{text: "ſиний", chapter: true, chapterStart: true},
		{text: "цвет", chapter: true, chapterEnd: true},
		{text: "Body"},
	}
	lines := wrap(source, 7, 0, 0, Theme{Chapter: ChapterStyle{Uppercase: true}})
	want := []int{0, len("Intro\n"), len("Intro\nſиний\n"), len("Intro\nſиний\nцвет\n")}
	var offsets []int
	for _, line := range lines {
		offsets = append(offsets, line.offset)
	}
	if !slices.Equal(offsets, want) {
		t.Fatalf("offsets = %v, want %v", offsets, want)
	}
}
