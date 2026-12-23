//go:build !windows

package termbox

import "testing"

func TestModifiedSpecialKeyEvents(t *testing.T) {
	for _, test := range []struct {
		sequence string
		key      Key
		mod      Modifier
	}{
		{"\x1b[1;2A", KeyArrowUp, ModShift},
		{"\x1b[1;5B", KeyArrowDown, ModCtrl},
		{"\x1b[1;6C", KeyArrowRight, ModCtrl | ModShift},
		{"\x1b[1;8D", KeyArrowLeft, ModCtrl | ModShift | ModAlt},
		{"\x1b[6;5~", KeyPgdn, ModCtrl},
		{"\x1b[5;2~", KeyPgup, ModShift},
		{"\x1b[1;5H", KeyHome, ModCtrl},
		{"\x1b[1;4F", KeyEnd, ModShift | ModAlt},
		{"\x1b[1;5P", KeyF1, ModCtrl},
		{"\x1b[24;6~", KeyF12, ModCtrl | ModShift},
		{"\x1b[a", KeyArrowUp, ModShift},
		{"\x1b[b", KeyArrowDown, ModShift},
		{"\x1b[c", KeyArrowRight, ModShift},
		{"\x1b[d", KeyArrowLeft, ModShift},
		{"\x1bOa", KeyArrowUp, ModCtrl},
		{"\x1bOb", KeyArrowDown, ModCtrl},
		{"\x1bOc", KeyArrowRight, ModCtrl},
		{"\x1bOd", KeyArrowLeft, ModCtrl},
		{"\x1b[7$", KeyHome, ModShift},
		{"\x1b[8^", KeyEnd, ModCtrl},
		{"\x1b[3@", KeyDelete, ModCtrl | ModShift},
	} {
		got := ParseEvent([]byte(test.sequence + "z"))
		if got.Type != EventKey || got.N != len(test.sequence) || got.Key != test.key || got.Mod != test.mod {
			t.Errorf("ParseEvent(%q) = %+v, want key %d with modifier %d", test.sequence, got, test.key, test.mod)
		}
	}
}

func TestEscapeRemainsSeparateFromFollowingOrdinaryKey(t *testing.T) {
	got := ParseEvent([]byte("\x1bq"))
	if got.Type != EventKey || got.N != 1 || got.Key != KeyEsc {
		t.Fatalf("ParseEvent(Escape then q) = %+v, want the standalone Escape", got)
	}
}
