//go:build !windows

package termbox

import "testing"

func TestApplicationKeypadEmitsOneKeyEvent(t *testing.T) {
	for _, test := range []struct {
		code byte
		key  Key
		ch   rune
	}{
		{'p', 0, '0'}, {'q', 0, '1'}, {'r', 0, '2'}, {'s', 0, '3'}, {'t', 0, '4'},
		{'u', 0, '5'}, {'v', 0, '6'}, {'w', 0, '7'}, {'x', 0, '8'}, {'y', 0, '9'},
		{'j', 0, '*'}, {'k', 0, '+'}, {'l', 0, ','}, {'m', 0, '-'},
		{'n', 0, '.'}, {'o', 0, '/'}, {'X', 0, '='}, {'E', 0, '5'},
		{'M', KeyEnter, 0}, {'I', KeyTab, 0}, {' ', KeySpace, 0},
		{'P', KeyF1, 0}, {'Q', KeyF2, 0}, {'R', KeyF3, 0}, {'S', KeyF4, 0},
	} {
		input := []byte{0x1b, 'O', test.code, 'z'}
		got := ParseEvent(input)
		if got.Type != EventKey || got.N != 3 || got.Key != test.key || got.Ch != test.ch || got.Mod != 0 {
			t.Errorf("ParseEvent(%q) = %+v, want one event with key %d, rune %q", input, got, test.key, test.ch)
		}
	}
}
