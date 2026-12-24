// Package mobi imports classic Mobipocket books.
package mobi

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/bookhtml"

	"golang.org/x/text/encoding/charmap"
)

const (
	maxHeader = 8 << 20
	maxText   = 64 << 20
	maxRecord = 64 << 20
)

type database struct {
	in         io.ReaderAt
	offsets    []int64
	header     []byte
	metadata   book.Metadata
	language   string
	encoding   uint32
	textCount  int
	textLength int
	records    int // Number of records in the classic rendition.
	cover      uint32
}

func Open(filename string) (*book.Book, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return OpenReader(f, info.Size())
}

func OpenReader(in io.ReaderAt, size int64) (*book.Book, error) {
	db, err := readDatabase(in, size)
	if err != nil {
		return nil, err
	}
	data, err := db.text()
	if err != nil {
		return nil, err
	}
	ncx := db.index()
	doc, err := db.parseHTML(data, ncx)
	if err != nil {
		return nil, fmt.Errorf("MOBI HTML: %w", err)
	}
	body := bookhtml.FirstElement(doc, "body")
	if body == nil {
		return nil, fmt.Errorf("MOBI has no reading content")
	}
	b := &book.Book{Title: db.metadata.Title, Authors: db.metadata.Authors, Language: db.language, Resources: make(map[string]book.Resource)}
	images := db.images(b)
	reader := bookhtml.Reader{
		ID:        func(id string) string { return id },
		Image:     images.resolve,
		Link:      link,
		PageBreak: "mbp:pagebreak",
	}
	contents := htmlContents(doc)
	b.Contents = reader.Blocks(body, book.Inline{})
	b.TOC = resolveTOC(b.Contents, ncx, contents)
	if !readable(b.Contents) {
		return nil, fmt.Errorf("MOBI has no reading content")
	}
	return b, nil
}

func readable(blocks []book.Block) bool {
	for _, block := range blocks {
		for _, run := range block.Inlines {
			if run.ResourceID != "" || strings.TrimSpace(run.Text) != "" {
				return true
			}
		}
		if readable(block.Children) {
			return true
		}
	}
	return false
}

func ReadMetadata(filename string) (book.Metadata, error) {
	f, err := os.Open(filename)
	if err != nil {
		return book.Metadata{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return book.Metadata{}, err
	}
	return ReadMetadataReader(f, info.Size())
}

// ReadMetadataReader reads the record directory and record zero.
func ReadMetadataReader(in io.ReaderAt, size int64) (book.Metadata, error) {
	db, err := readDatabase(in, size)
	if err != nil {
		return book.Metadata{}, err
	}
	return db.metadata, nil
}

func readDatabase(in io.ReaderAt, size int64) (*database, error) {
	var palm [78]byte
	if size < int64(len(palm)) {
		return nil, fmt.Errorf("truncated MOBI database header")
	}
	if _, err := in.ReadAt(palm[:], 0); err != nil {
		return nil, fmt.Errorf("MOBI database header: %w", err)
	}
	count := int(binary.BigEndian.Uint16(palm[76:]))
	end := int64(len(palm) + count*8)
	if string(palm[60:68]) != "BOOKMOBI" || count < 2 || end > size {
		return nil, fmt.Errorf("invalid MOBI record directory")
	}
	directory := make([]byte, count*8)
	if _, err := in.ReadAt(directory, int64(len(palm))); err != nil {
		return nil, fmt.Errorf("MOBI record directory: %w", err)
	}
	db := &database{in: in, offsets: make([]int64, count+1), records: count, cover: 0xffffffff}
	for i := 0; i < count; i++ {
		offset := int64(binary.BigEndian.Uint32(directory[i*8:]))
		if offset < end || offset >= size || i > 0 && offset <= db.offsets[i-1] {
			return nil, fmt.Errorf("invalid MOBI record %d offset", i)
		}
		db.offsets[i] = offset
	}
	db.offsets[count] = size
	if db.offsets[1]-db.offsets[0] > maxHeader {
		return nil, fmt.Errorf("MOBI header too large")
	}
	header, err := db.record(0)
	if err != nil {
		return nil, err
	}
	if err := db.readHeader(header); err != nil {
		return nil, err
	}
	return db, nil
}

func (db *database) record(index int) ([]byte, error) {
	if index < 0 || index >= db.records {
		return nil, fmt.Errorf("missing MOBI record %d", index)
	}
	size := db.offsets[index+1] - db.offsets[index]
	if size > maxRecord {
		return nil, fmt.Errorf("MOBI record %d too large", index)
	}
	data := make([]byte, size)
	if _, err := db.in.ReadAt(data, db.offsets[index]); err != nil {
		return nil, fmt.Errorf("MOBI record %d: %w", index, err)
	}
	return data, nil
}

func (db *database) readHeader(data []byte) error {
	if len(data) < 40 || string(data[16:20]) != "MOBI" {
		return fmt.Errorf("invalid MOBI header")
	}
	length := binary.BigEndian.Uint32(data[20:])
	if length < 80 || length > uint32(len(data)-16) {
		return fmt.Errorf("invalid MOBI header length")
	}
	db.header = data[:16+length]
	version := binary.BigEndian.Uint32(data[36:])
	if version >= 8 || binary.BigEndian.Uint32(data[24:]) == 248 {
		return fmt.Errorf("KF8-only book is unsupported")
	}
	if binary.BigEndian.Uint16(data[12:]) != 0 {
		return fmt.Errorf("DRM-protected MOBI book is unsupported")
	}
	db.encoding = binary.BigEndian.Uint32(data[28:])
	if db.encoding != 65001 && db.encoding != 1252 {
		return fmt.Errorf("unsupported MOBI encoding %d", db.encoding)
	}
	db.textCount = int(binary.BigEndian.Uint16(data[8:]))
	if db.textCount == 0 || db.textCount >= len(db.offsets)-1 {
		return fmt.Errorf("invalid MOBI text record count")
	}
	if binary.BigEndian.Uint32(data[4:]) > maxText {
		return fmt.Errorf("MOBI text too large")
	}
	db.textLength = int(binary.BigEndian.Uint32(data[4:]))
	db.language = localeLanguage(byte(binary.BigEndian.Uint32(data[92:])))
	end := len(db.header)
	if end >= 132 && binary.BigEndian.Uint32(data[128:])&64 != 0 {
		n, err := db.exth(data[end:])
		if err != nil {
			return err
		}
		end += n
	}
	offset, n := binary.BigEndian.Uint32(data[84:]), binary.BigEndian.Uint32(data[88:])
	if n != 0 {
		if offset < uint32(end) || offset > uint32(len(data)) || n > uint32(len(data))-offset {
			return fmt.Errorf("invalid MOBI full name")
		}
		if db.metadata.Title == "" {
			title, err := db.decode(data[offset : offset+n])
			if err != nil {
				return err
			}
			db.metadata.Title = strings.TrimSpace(title)
		}
	}
	return nil
}

func localeLanguage(id byte) string {
	return map[byte]string{
		1: "ar", 4: "zh", 5: "cs", 6: "da", 7: "de", 8: "el", 9: "en", 10: "es", 11: "fi", 12: "fr", 13: "he", 14: "hu", 16: "it", 17: "ja", 18: "ko", 19: "nl", 20: "no", 21: "pl", 22: "pt", 24: "ro", 25: "ru", 29: "sv", 31: "tr", 34: "uk", 35: "be", 36: "sl", 37: "et", 38: "lv", 39: "lt", 42: "vi", 57: "hi",
	}[id]
}

func (db *database) exth(data []byte) (int, error) {
	if len(data) < 12 || string(data[:4]) != "EXTH" {
		return 0, fmt.Errorf("invalid MOBI EXTH header")
	}
	n := binary.BigEndian.Uint32(data[4:])
	if n < 12 || n > uint32(len(data)) {
		return 0, fmt.Errorf("invalid MOBI EXTH length")
	}
	count := binary.BigEndian.Uint32(data[8:])
	records := data[12:n]
	for i := uint32(0); i < count; i++ {
		if len(records) < 8 {
			return 0, fmt.Errorf("truncated MOBI EXTH record")
		}
		tag, size := binary.BigEndian.Uint32(records), binary.BigEndian.Uint32(records[4:])
		if size < 8 || size > uint32(len(records)) {
			return 0, fmt.Errorf("invalid MOBI EXTH record size")
		}
		value := records[8:size]
		records = records[size:]
		switch tag {
		case 201:
			if len(value) == 4 {
				db.cover = binary.BigEndian.Uint32(value)
			}
		case 121:
			if len(value) == 4 {
				boundary := binary.BigEndian.Uint32(value)
				if boundary > uint32(db.textCount) && boundary < uint32(db.records) {
					db.records = int(boundary)
				}
			}
		case 100, 503, 524:
			text, err := db.decode(value)
			if err != nil {
				return 0, err
			}
			text = strings.TrimSpace(text)
			if text == "" {
				continue
			}
			switch tag {
			case 100:
				db.metadata.Authors = append(db.metadata.Authors, text)
			case 503:
				if db.metadata.Title == "" {
					db.metadata.Title = text
				}
			case 524:
				db.language = text
			}
		}
	}
	if len(records) > 3 || len(bytes.Trim(records, "\x00")) != 0 {
		return 0, fmt.Errorf("invalid MOBI EXTH record count")
	}
	return int(n), nil
}

func (db *database) decode(data []byte) (string, error) {
	return decode(data, db.encoding)
}

func decode(data []byte, encoding uint32) (string, error) {
	if encoding == 1252 {
		decoded, err := charmap.Windows1252.NewDecoder().Bytes(data)
		return string(decoded), err
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("invalid MOBI UTF-8 encoding")
	}
	return string(data), nil
}
