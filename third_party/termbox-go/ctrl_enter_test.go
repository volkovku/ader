//go:build !windows

package termbox

import "testing"

func TestCtrlEnter(t *testing.T) {
	for _, seq := range []string{"\x1b[13;5u", "\x1b[27;5;13~"} {
		for split := 1; split < len(seq); split++ {
			var event Event
			if extract_event([]byte(seq[:split]), &event, true) != esc_wait || event.N != 0 {
				t.Fatalf("split %q: %+v", seq[:split], event)
			}
		}
		got := ParseEvent([]byte(seq + "x"))
		if got.Key != KeyCtrlEnter || got.N != len(seq) || got.Mod != 0 {
			t.Fatalf("%q = %+v", seq, got)
		}
	}
	for _, seq := range []string{"\r", "\x1b[13;2u", "\x1b[27;5;9~", "\x1b[13;5~", "\x1b[13;6u", "\x1b[1;5A", "\x1bx"} {
		if got := ParseEvent([]byte(seq)); got.Key == KeyCtrlEnter {
			t.Fatalf("%q = %+v", seq, got)
		}
	}
}
