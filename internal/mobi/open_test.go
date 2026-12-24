package mobi_test

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"

	"ader/internal/mobi"
	"ader/internal/mobi/mobitest"
)

func dictionary(phrase, literal []byte) [][]byte {
	huff := make([]byte, 24+1024+256)
	copy(huff, "HUFF")
	binary.BigEndian.PutUint32(huff[4:], 24)
	binary.BigEndian.PutUint32(huff[8:], 24)
	binary.BigEndian.PutUint32(huff[12:], 1048)
	// Eight-bit codes 1 and 0 select dictionary entries 0 and 1.
	for i := 0; i < 256; i++ {
		binary.BigEndian.PutUint32(huff[24+4*i:], 0x188)
	}
	binary.BigEndian.PutUint32(huff[1048+7*8+4:], 1)
	cdic := []byte("CDIC\x00\x00\x00\x10\x00\x00\x00\x02\x00\x00\x00\x01")
	cdic = binary.BigEndian.AppendUint16(cdic, 4)
	cdic = binary.BigEndian.AppendUint16(cdic, uint16(6+len(phrase)))
	cdic = binary.BigEndian.AppendUint16(cdic, uint16(len(phrase)))
	cdic = append(cdic, phrase...)
	cdic = binary.BigEndian.AppendUint16(cdic, 0x8000|uint16(len(literal)))
	cdic = append(cdic, literal...)
	return [][]byte{huff, cdic}
}

func TestMOBIHuffAndHybrid(t *testing.T) {
	body := []byte("<p>Once</p>")
	input := mobitest.Book{Version: 7, Text: [][]byte{body}}
	raw := input.Bytes()
	want, err := mobi.OpenReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	kf8 := mobitest.Book{Version: 8, Text: [][]byte{[]byte("Again")}}.Bytes()
	input.Extra = [][]byte{[]byte("BOUNDARY"), kf8[96:binary.BigEndian.Uint32(kf8[86:])], []byte("Again")}
	input.Boundary = 2
	input.Length = uint32(len(body))
	for _, fixture := range []mobitest.Book{input, {Version: 7, Compression: 17480, Length: input.Length, Text: [][]byte{{1}}, Extra: dictionary([]byte{0}, body)}} {
		data := fixture.Bytes()
		got, err := mobi.OpenReader(bytes.NewReader(data), int64(len(data)))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("book = %+v, %v, want %+v", got, err, want)
		}
	}
}

func TestMOBIInvalidDictionary(t *testing.T) {
	badOffset := dictionary([]byte{0}, []byte("abc"))
	binary.BigEndian.PutUint16(badOffset[1][16:], 0xffff)
	for _, tc := range []struct {
		name  string
		extra [][]byte
	}{
		{"missing", nil}, {"offset", badOffset}, {"cycle", dictionary([]byte{1}, []byte("abc"))},
		{"reference", dictionary([]byte{2}, []byte("abc"))},
		{"expansion", dictionary([]byte{0, 0}, bytes.Repeat([]byte("X"), 4096))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := mobitest.Book{Compression: 17480, Length: 3, Text: [][]byte{{1}}, Extra: tc.extra}.Bytes()
			if got, err := mobi.OpenReader(bytes.NewReader(data), int64(len(data))); err == nil || got != nil {
				t.Fatalf("book = %+v, %v", got, err)
			}
		})
	}
}

func TestMOBIHeaderOnly(t *testing.T) {
	data := mobitest.Book{Title: "Header", Authors: []string{"Reader"}, Text: [][]byte{[]byte("body")}, Extra: [][]byte{[]byte("image")}}.Bytes()
	end := binary.BigEndian.Uint32(data[86:])
	meta, err := mobi.ReadMetadataReader(bytes.NewReader(data[:end]), int64(len(data)))
	if err != nil || meta.Title != "Header" {
		t.Fatalf("metadata = %+v, %v", meta, err)
	}
	// The EXTH header claims no records but its payload contains an author.
	start := binary.BigEndian.Uint32(data[78:])
	binary.BigEndian.PutUint32(data[start+256:], 0)
	if _, err := mobi.ReadMetadataReader(bytes.NewReader(data), int64(len(data))); err == nil {
		t.Fatal("accepted inconsistent EXTH record count")
	}
}

func TestMOBIIndexedTOC(t *testing.T) {
	const text = `<p>é</p><p>First</p><p>Second</p><nav role="doc-toc"><a href="#fallback">Fallback</a></nav><h1 id="fallback">Header</h1>`
	header := make([]byte, 192)
	copy(header, "INDX")
	binary.BigEndian.PutUint32(header[4:], 192)
	binary.BigEndian.PutUint32(header[24:], 1)
	binary.BigEndian.PutUint32(header[28:], 65001)
	binary.BigEndian.PutUint32(header[36:], 2)
	binary.BigEndian.PutUint32(header[52:], 1)
	index := append([]byte(nil), header...)
	index = append(index, []byte("TAGX\x00\x00\x00\x20\x00\x00\x00\x01")...)
	index = append(index, 1, 1, 1, 0, 3, 1, 2, 0, 4, 1, 4, 0, 21, 1, 8, 0, 0, 0, 0, 1)
	// filepos 9 and 21. The second entry has parent 0.
	data := append(header, 1, '0', 7, 0x89, 0x80, 0x80, 1, '1', 15, 0x95, 0x86, 0x81, 0x80)
	binary.BigEndian.PutUint32(data[20:], uint32(len(data)))
	binary.BigEndian.PutUint32(data[24:], 2)
	data = append(data, []byte("IDXT\x00\xc0\x00\xc6")...)
	input := mobitest.Book{Text: [][]byte{[]byte(text)}, Index: true, Extra: [][]byte{index, data, []byte("\x85Start\x85Child")}}
	for _, want := range []string{"Start", "Fallback"} {
		raw := input.Bytes()
		b, err := mobi.OpenReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatal(err)
		}
		if len(b.TOC) != 1 || b.TOC[0].Title != want {
			t.Fatalf("TOC = %+v, want %q", b.TOC, want)
		}
		if want == "Start" && (len(b.TOC[0].Children) != 1 || b.TOC[0].Children[0].Title != "Child") {
			t.Fatalf("TOC = %+v", b.TOC)
		}
		input.Extra[1] = []byte("broken")
	}
	// A maximum unsigned depth must not wrap on 32-bit builds.
	malformed := append([]byte(nil), data[:198]...)
	malformed = append(malformed, 1, '1', 15, 0x95, 0x86, 0x0f, 0x7f, 0x7f, 0x7f, 0xff, 0x80)
	binary.BigEndian.PutUint32(malformed[20:], uint32(len(malformed)))
	input.Extra[1] = append(malformed, []byte("IDXT\x00\xc0\x00\xc6")...)
	raw := input.Bytes()
	b, err := mobi.OpenReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(b.TOC) != 1 || b.TOC[0].Title != "Fallback" {
		t.Fatalf("invalid depth = %+v, %v", b, err)
	}
	// Repeated references must not amplify a single label indefinitely.
	const entries = 17
	binary.BigEndian.PutUint32(index[36:], entries)
	many := append([]byte(nil), data[:192]...)
	for i := 0; i < entries; i++ {
		many = append(many, 1, '0', 7, 0x89, 0x80, 0x80)
	}
	binary.BigEndian.PutUint32(many[20:], uint32(len(many)))
	binary.BigEndian.PutUint32(many[24:], entries)
	many = append(many, "IDXT"...)
	for i := 0; i < entries; i++ {
		many = binary.BigEndian.AppendUint16(many, uint16(192+6*i))
	}
	label := append([]byte{0x40, 0x00, 0x80}, bytes.Repeat([]byte("X"), 1<<20)...)
	input.Extra = [][]byte{index, many, label}
	raw = input.Bytes()
	b, err = mobi.OpenReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(b.TOC) != 1 || b.TOC[0].Title != "Fallback" {
		t.Fatal("oversized labels should use HTML navigation")
	}
}

func TestMOBITextRecords(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input mobitest.Book
		want  string
	}{
		{"split", mobitest.Book{Flags: 7, Length: uint32(len("<p>Привет &amp; мир</p>")), Text: [][]byte{
			[]byte("<p>\xd0\x9f\x01x\x82\x81"), []byte("\x9fривет &am\x00\x81\x81"), []byte("p; мир</p>extra\x00\x81\x81"),
		}}, "Привет & мир"},
		{"PalmDOC", mobitest.Book{Compression: 2, Encoding: 1252, Locale: 0x409, Length: uint32(len("<p>abcabcabc xyz\x80</p>")), Text: [][]byte{
			[]byte("<p>abc\x80\x1b\xf8"), []byte("yz\x01\x80</p>"),
		}}, "abcabcabc xyz€"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := tc.input.Bytes()
			b, err := mobi.OpenReader(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatal(err)
			}
			if len(b.Contents) != 1 || len(b.Contents[0].Inlines) != 1 || b.Contents[0].Inlines[0].Text != tc.want {
				t.Fatalf("content = %+v, want %q", b.Contents, tc.want)
			}
			if tc.input.Locale == 0x409 && b.Language != "en" {
				t.Fatalf("language = %q", b.Language)
			}
		})
	}
}

func TestMOBICorruptRecords(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input mobitest.Book
	}{
		{"distance", mobitest.Book{Compression: 2, Text: [][]byte{[]byte("a\x80\x10")}}},
		{"zero distance", mobitest.Book{Compression: 2, Text: [][]byte{[]byte("a\x80\x00")}}},
		{"short reference", mobitest.Book{Compression: 2, Text: [][]byte{[]byte("a\x80")}}},
		{"short literal", mobitest.Book{Compression: 2, Text: [][]byte{[]byte("\x03ab")}}},
		{"bad trailer", mobitest.Book{Flags: 2, Text: [][]byte{[]byte("abc\x99")}}},
		{"short overlap", mobitest.Book{Flags: 1, Text: [][]byte{[]byte("a\x03")}}},
		{"unsupported", mobitest.Book{Compression: 3, Text: [][]byte{[]byte("abc")}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := tc.input.Bytes()
			if b, err := mobi.OpenReader(bytes.NewReader(data), int64(len(data))); err == nil || b != nil {
				t.Fatalf("open = %+v, %v", b, err)
			}
		})
	}
}
