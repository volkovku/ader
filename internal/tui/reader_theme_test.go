package tui

import "testing"

func TestThemePreviewRecolorsWithoutReflow(t *testing.T) {
	r := AppPresenter{Reader: Reader{SourceLines: []SourceLine{
		{Text: "Book", TitleRole: BookTitleText},
		{Text: "Chapter", Chapter: true, ChapterStart: true, ChapterEnd: true},
		{Text: "Body"},
	}}, themeIndex: ThemeIndexForID(DefaultThemeID)}
	r.Paginate(24, 3, 1, r.activeTheme())
	wrapped := &r.Wrapped[0]
	before := terminalForTest(&r).pageText(r.CurrentPage, r.PageWidth)
	r.themePicker = &themePicker{OpenList: OpenList{Selected: ThemeIndexForID("darcula")}}
	r.Paginate(24, 3, 1, r.activeTheme())
	if Themes[r.themeIndex].ID != DefaultThemeID || &r.Wrapped[0] != wrapped || terminalForTest(&r).pageText(r.CurrentPage, r.PageWidth) == before {
		t.Fatal("preview should recolor the page without reflow or changing the confirmed theme")
	}
	r.themePicker = nil
	r.Paginate(24, 3, 1, r.activeTheme())
	if terminalForTest(&r).pageText(r.CurrentPage, r.PageWidth) != before {
		t.Fatal("closing preview should restore the confirmed colors")
	}
}
