package tui

import (
	"slices"
	"testing"
)

func TestWindowsClipboardUnicodePayload(t *testing.T) {
	value, err := windowsClipboardUTF16("é e\u0301\n😀\r\n界\rΩ\n")
	if err != nil {
		t.Fatal(err)
	}
	want := []uint16{'é', ' ', 'e', 0x0301, '\r', '\n', 0xd83d, 0xde00, '\r', '\n', '界', '\r', '\n', 'Ω', '\r', '\n', 0}
	if !slices.Equal(value, want) {
		t.Fatalf("CF_UNICODETEXT payload = %04x, want %04x", value, want)
	}
	if _, err := windowsClipboardUTF16("before\x00after"); err == nil {
		t.Fatal("embedded NUL would truncate the clipboard payload")
	}
}
