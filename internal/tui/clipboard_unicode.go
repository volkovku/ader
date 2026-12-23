package tui

import (
	"errors"
	"unicode/utf16"
)

// windowsClipboardUTF16 produces the NUL-terminated CF_UNICODETEXT payload.
func windowsClipboardUTF16(text string) ([]uint16, error) {
	value := make([]uint16, 0, len(text)+1)
	for i, ch := range text {
		switch ch {
		case 0:
			return nil, errors.New("clipboard text contains NUL")
		case '\r':
			if i+1 == len(text) || text[i+1] != '\n' {
				value = append(value, '\r', '\n')
			}
		case '\n':
			value = append(value, '\r', '\n')
		default:
			value = utf16.AppendRune(value, ch)
		}
	}
	return append(value, 0), nil
}
