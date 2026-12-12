package tui

import (
	"slices"
	"testing"
)

func TestThemePickerOrder(t *testing.T) {
	names := make([]string, 0, len(themes))
	for _, theme := range themes {
		names = append(names, theme.Name)
	}
	if !slices.IsSorted(names) {
		t.Fatalf("theme names are out of order: %v", names)
	}
	for _, name := range []string{
		"Catppuccin Frappé", "Catppuccin Latte", "Catppuccin Macchiato", "Catppuccin Mocha", "Rosé Pine", "Tokyo Night",
		"Cyberdream", "Everforest", "Moonfly", "Nightfox", "Nord", "Nordic", "One Dark",
	} {
		if first := slices.Index(names, name); first < 0 || first+1 < len(names) && names[first+1] == name {
			t.Errorf("want exactly one %q in %v", name, names)
		}
	}
}
