package mobi

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strconv"

	"ader/internal/book"
	"ader/internal/bookhtml"

	"golang.org/x/net/html"
)

type images struct {
	db        *database
	book      *book.Book
	first     uint32
	resolved  map[uint32]string
	remaining int64
}

func (db *database) images(b *book.Book) *images {
	src := &images{db: db, book: b, resolved: make(map[uint32]string), remaining: 64 << 20}
	if len(db.header) >= 112 {
		src.first = binary.BigEndian.Uint32(db.header[108:])
		b.CoverID = src.resource(db.cover)
	}
	return src
}

func (src *images) resolve(node *html.Node) string {
	index, err := strconv.ParseUint(bookhtml.Attr(node, "recindex"), 10, 32)
	if err != nil || index == 0 {
		return ""
	}
	return src.resource(uint32(index - 1))
}

func (src *images) resource(offset uint32) string {
	db := src.db
	if src.first <= uint32(db.textCount) || src.first >= uint32(db.records) || offset >= uint32(db.records)-src.first {
		return ""
	}
	index := src.first + offset
	if id, ok := src.resolved[index]; ok {
		return id
	}
	src.resolved[index] = ""
	size := db.offsets[index+1] - db.offsets[index]
	if size > src.remaining {
		return ""
	}
	src.remaining -= size
	data, err := db.record(int(index))
	if err != nil {
		return ""
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "jpeg" && format != "gif" && format != "png" {
		return ""
	}
	id := "mobi:image:" + strconv.Itoa(int(index))
	src.book.Resources[id] = book.Resource{MediaType: "image/" + format, Data: data}
	src.resolved[index] = id
	return id
}
