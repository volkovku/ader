package termbox

import "testing"

func TestWindowsCtrlEnter(t *testing.T) {
	for _, ctrl := range []dword{left_ctrl_pressed, right_ctrl_pressed} {
		got, ok := key_event_record_to_event(&key_event_record{key_down: 1, virtual_key_code: vk_enter, control_key_state: ctrl})
		if !ok || got.Key != KeyCtrlEnter || got.Mod != 0 {
			t.Fatalf("Ctrl+Enter = %+v", got)
		}
	}
}
