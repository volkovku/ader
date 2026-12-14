package fb2

import (
	"strings"
	"testing"

	"ader/internal/book"
	"golang.org/x/text/encoding/charmap"
)

func TestFormattingScripts(t *testing.T) {
	b, err := decode(strings.NewReader(`<FictionBook><body><section><p>H<sub>2</sub>O</p>
<p>x<sup>2</sup></p></section></body></FictionBook>`))
	if err != nil {
		t.Fatal(err)
	}
	for i, kind := range []book.InlineKind{book.Subscript, book.Superscript} {
		runs := b.Contents[0].Children[i].Inlines
		if len(runs) < 4 || runs[1].Kind != kind || runs[2].Text != "2" || runs[3].Kind != book.ScriptEnd {
			t.Fatalf("unexpected script runs: %+v", runs)
		}
	}
}

func TestDecode(t *testing.T) {
	const source = `<?xml version="1.0" encoding="windows-1251"?>
<FictionBook xmlns:l="http://www.w3.org/1999/xlink">
<description><title-info><book-title>Книга</book-title><author><first-name>Анна</first-name><last-name>Иванова</last-name></author><coverpage><image l:href="#cover"/></coverpage></title-info></description>
<body><section id="one"><p>До <strong><emphasis>слова</emphasis></strong> <a l:href="#note">1</a></p></section></body>
<body name="notes"><section id="note"><p>Примечание</p></section></body>
<binary id="cover" content-type="image/png">YQ==</binary></FictionBook>`
	encoded, err := charmap.Windows1251.NewEncoder().String(source)
	if err != nil {
		t.Fatal(err)
	}
	b, err := decode(strings.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Книга" || len(b.Authors) != 1 || b.Authors[0] != "Анна Иванова" || b.CoverID != "cover" || string(b.Resources[b.CoverID].Data) != "a" {
		t.Fatalf("unexpected metadata for %q", b.Title)
	}
	if len(b.Contents) != 2 || b.Contents[0].Kind != book.Section || b.Contents[1].ID != "note" {
		t.Fatalf("unexpected sections: %+v", b.Contents)
	}
	runs := b.Contents[0].Children[0].Inlines
	if len(runs) != 4 || runs[0].Text != "До " || !(runs[1].Emphasis && runs[1].Strong) || runs[1].Text != "слова" || runs[3].Link != "#note" {
		t.Fatalf("unexpected runs: %+v", runs)
	}
}
