package tui

import "testing"

func TestResizeExitsHelpWithItsThemeParent(t *testing.T) {
	r := &AppPresenter{}
	r.Resize(80, 20)
	r.ThemePicker(ShowThemes)
	r.HelpInput(ToggleHelp)
	if top := r.stack.Top(); top == nil || top.Name != HelpPane {
		t.Fatalf("active route = %+v, want Help", top)
	}

	r.Resize(80, 4)
	if top := r.stack.Top(); top == nil || top.Name != readerRoute {
		t.Fatalf("active route after hiding Themes = %+v, want reader", top)
	}
	if r.Themes().Open || r.Help() != "" {
		t.Fatalf("resize left Themes %+v and Help %q", r.Themes(), r.Help())
	}
}
