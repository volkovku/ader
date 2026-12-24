// Package mobitest builds deterministic Palm database fixtures for importer tests.
package mobitest

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

type Book struct {
	Title, Updated                                                    string
	Authors                                                           []string
	Version, Encoding, Locale, Compression, Encryption, Length, Flags uint32
	Text, Extra                                                       [][]byte
	Boundary                                                          uint32
	Cover                                                             bool
	Index                                                             bool
}

func (b Book) Bytes() []byte {
	h := make([]byte, 248)
	put := func(offset int, value uint32) { binary.BigEndian.PutUint32(h[offset:], value) }
	if b.Version == 0 {
		b.Version = 6
	}
	if b.Compression == 0 {
		b.Compression = 1
	}
	if b.Encoding == 0 {
		b.Encoding = 65001
	}
	if b.Length == 0 {
		for _, record := range b.Text {
			b.Length += uint32(len(record))
		}
	}
	binary.BigEndian.PutUint16(h, uint16(b.Compression))
	put(4, b.Length)
	binary.BigEndian.PutUint16(h[8:], uint16(len(b.Text)))
	binary.BigEndian.PutUint16(h[10:], 4096)
	binary.BigEndian.PutUint16(h[12:], uint16(b.Encryption))
	copy(h[16:], "MOBI")
	put(20, 232)
	put(24, 2)
	put(28, b.Encoding)
	put(36, b.Version)
	put(92, b.Locale)
	put(108, 0xffffffff)
	if b.Cover {
		put(108, uint32(len(b.Text)+1))
	}
	if b.Compression == 17480 {
		put(112, uint32(1+len(b.Text)))
		put(116, uint32(len(b.Extra)))
	}
	put(128, 64)
	put(168, 0xffffffff)
	put(240, b.Flags)
	put(244, 0xffffffff)
	if b.Index {
		put(244, uint32(len(b.Text)+1))
	}
	h = append(h, []byte("EXTH")...)
	h = append(h, make([]byte, 8)...)
	var count uint32
	field := func(tag uint32, value string) {
		count++
		h = binary.BigEndian.AppendUint32(h, tag)
		h = binary.BigEndian.AppendUint32(h, uint32(len(value)+8))
		h = append(h, value...)
	}
	for _, author := range b.Authors {
		field(100, author)
	}
	if b.Updated != "" {
		field(503, b.Updated)
	}
	if b.Boundary != 0 {
		field(121, string(binary.BigEndian.AppendUint32(nil, b.Boundary)))
	}
	if b.Cover {
		field(201, "\x00\x00\x00\x00")
	}
	put(252, uint32(len(h)-248))
	put(256, count)
	put(84, uint32(len(h)))
	put(88, uint32(len(b.Title)))
	h = append(h, b.Title...)
	records := append([][]byte{h}, b.Text...)
	records = append(records, b.Extra...)
	data := make([]byte, 80+8*len(records))
	copy(data[60:], "BOOKMOBI")
	binary.BigEndian.PutUint16(data[76:], uint16(len(records)))
	for i, record := range records {
		binary.BigEndian.PutUint32(data[78+8*i:], uint32(len(data)))
		data = append(data, record...)
	}
	return data
}

func (b Book) Write(t *testing.T, dir, name string) string {
	t.Helper()
	filename := filepath.Join(dir, name)
	if err := os.WriteFile(filename, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return filename
}
