package tui

import "testing"

func TestFooterLine(t *testing.T) {
	reading := reader{currentPage: 2, totalPages: 12}
	for _, tc := range []struct {
		reader reader
		width  int
		want   string
	}{
		{reader{}, 9, "l Layout "},
		{reading, 16, "l Layout  [2/12]"},
		{reading, 6, "[2/12]"},
		{reading, 3, "l L"},
	} {
		if got := tc.reader.footerLine(tc.width); got != tc.want {
			t.Errorf("footerLine(%d) = %q, want %q", tc.width, got, tc.want)
		}
	}
}
