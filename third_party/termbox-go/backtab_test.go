//go:build !windows

package termbox

import "testing"

func TestBacktab(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  Key
	}{{"\x1b[Z", KeyBacktab}, {"\t", KeyTab}} {
		if got := ParseEvent([]byte(tc.input)); got.Type != EventKey || got.Key != tc.want || got.N != len(tc.input) {
			t.Errorf("ParseEvent(%q) = %+v, want key %d", tc.input, got, tc.want)
		}
	}
}
