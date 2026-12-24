//go:build !windows
// +build !windows

package termbox

// parseSpecialKey parses the part of a special key sequence after Escape.
// partial reports a prefix that should wait for more terminal input.
func parseSpecialKey(event *Event, seq []byte) (length int, partial bool) {
	if len(seq) == 0 {
		return 0, true
	}
	if seq[0] != '[' && seq[0] != 'O' {
		return 0, false
	}
	if len(seq) == 1 {
		return 0, true
	}

	for _, key := range []string{"[13;5u", "[27;5;13~"} {
		if len(seq) >= len(key) && string(seq[:len(key)]) == key {
			return modifiedKeyEvent(event, KeyCtrlEnter, 0, len(key))
		}
		if len(seq) < len(key) && string(seq) == key[:len(seq)] {
			return 0, true
		}
	}

	// rxvt uses lowercase CSI for Shift arrows and lowercase SS3 for Ctrl arrows.
	if code := seq[1]; code >= 'a' && code <= 'd' {
		mod := ModShift
		if seq[0] == 'O' {
			mod = ModCtrl
		}
		return modifiedKeyEvent(event, letterKey(code-'a'+'A'), mod, 2)
	}
	if seq[0] == 'O' {
		return parseApplicationKeypad(event, seq[1])
	}

	if key := letterKey(seq[1]); key != 0 {
		return modifiedKeyEvent(event, key, 0, 2)
	}

	index, code := 1, 0
	for index < len(seq) && index <= 2 && seq[index] >= '0' && seq[index] <= '9' {
		code = code*10 + int(seq[index]-'0')
		index++
	}
	numeric := tildeKey(code)
	if code != 1 && numeric == 0 {
		return 0, false
	}
	if index == len(seq) {
		return 0, true
	}
	switch seq[index] {
	case '$':
		return modifiedKeyEvent(event, numeric, ModShift, index+1)
	case '^':
		return modifiedKeyEvent(event, numeric, ModCtrl, index+1)
	case '@':
		return modifiedKeyEvent(event, numeric, ModCtrl|ModShift, index+1)
	case ';':
		// xterm encodes one plus the Shift, Alt, and Control bit mask.
		if len(seq) == index+1 {
			return 0, true
		}
		modifier := seq[index+1] - '1'
		if modifier > 7 {
			return 0, false
		}
		if len(seq) == index+2 {
			return 0, true
		}
		var mod Modifier
		if modifier&1 != 0 {
			mod |= ModShift
		}
		if modifier&2 != 0 {
			mod |= ModAlt
		}
		if modifier&4 != 0 {
			mod |= ModCtrl
		}
		if seq[index+2] == '~' {
			return modifiedKeyEvent(event, numeric, mod, index+3)
		}
		if code == 1 {
			return modifiedKeyEvent(event, letterKey(seq[index+2]), mod, index+3)
		}
	}
	return 0, false
}

func parseApplicationKeypad(event *Event, code byte) (int, bool) {
	var key Key
	var ch rune
	switch {
	case code >= 'p' && code <= 'y':
		ch = rune('0' + code - 'p')
	case code >= 'j' && code <= 'o':
		ch = rune("*+,-./"[code-'j'])
	default:
		switch code {
		case 'E':
			ch = '5'
		case 'X':
			ch = '='
		case 'M':
			key = KeyEnter
		case 'I':
			key = KeyTab
		case ' ':
			key = KeySpace
		default:
			key = letterKey(code)
		}
	}
	if key == 0 && ch == 0 {
		return 0, false
	}
	event.Key, event.Ch = key, ch
	return 2, false
}

func modifiedKeyEvent(event *Event, key Key, mod Modifier, length int) (int, bool) {
	if key == 0 {
		return 0, false
	}
	event.Ch, event.Key = 0, key
	event.Mod |= mod
	return length, false
}

func letterKey(code byte) Key {
	switch code {
	case 'A':
		return KeyArrowUp
	case 'B':
		return KeyArrowDown
	case 'C':
		return KeyArrowRight
	case 'D':
		return KeyArrowLeft
	case 'F':
		return KeyEnd
	case 'H':
		return KeyHome
	case 'P', 'Q', 'R', 'S':
		return KeyF1 - Key(code-'P')
	case 'Z':
		return KeyBacktab
	}
	return 0
}

func tildeKey(code int) Key {
	keys := [...]Key{
		1: KeyHome, 2: KeyInsert, 3: KeyDelete, 4: KeyEnd,
		5: KeyPgup, 6: KeyPgdn, 7: KeyHome, 8: KeyEnd,
		11: KeyF1, 12: KeyF2, 13: KeyF3, 14: KeyF4, 15: KeyF5,
		17: KeyF6, 18: KeyF7, 19: KeyF8, 20: KeyF9, 21: KeyF10,
		23: KeyF11, 24: KeyF12,
	}
	if code >= len(keys) {
		return 0
	}
	return keys[code]
}
