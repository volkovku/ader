package gocui

import "testing"

func TestItalicEscapeSequences(t *testing.T) {
	for _, mode := range []OutputMode{OutputNormal, Output256} {
		ei := newEscapeInterpreter(mode)
		for _, step := range []struct {
			sequence string
			want     Attribute
		}{
			{"\x1b[3m", AttrItalic},
			{"\x1b[0m", ColorDefault},
			{"\x1b[31;1;3m", ColorRed | AttrBold | AttrItalic},
			{"\x1b[23m", ColorRed | AttrBold},
			{"\x1b[0m", ColorDefault},
		} {
			for _, ch := range step.sequence {
				if escaped, err := ei.parseOne(ch); !escaped || err != nil {
					t.Fatalf("mode %v rejected %q: %v", mode, step.sequence, err)
				}
			}
			if ei.curFgColor != step.want {
				t.Fatalf("mode %v after %q: got %v, want %v", mode, step.sequence, ei.curFgColor, step.want)
			}
		}
	}

	ei := newEscapeInterpreter(Output256)
	for _, ch := range "\x1b[38;5;223;1;3m" {
		if escaped, err := ei.parseOne(ch); !escaped || err != nil {
			t.Fatalf("rejected 256-color italic sequence: %v", err)
		}
	}
	if ei.curFgColor != 224|AttrBold|AttrItalic {
		t.Fatalf("256-color italic attribute = %v", ei.curFgColor)
	}
}
