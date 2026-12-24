package bookexport

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"ader/internal/book"
)

const (
	mobiHeaderLimit = 8 << 20
	mobiTextLimit   = 64 << 20
	mobiRecordLimit = 64 << 20
	mobiChunk       = 4096
)

func (MOBI) Validate(meta book.Metadata) error {
	if strings.TrimSpace(meta.Title) == "" {
		return errors.New("Enter a title")
	}
	if len(meta.Title) > mobiHeaderLimit {
		return errors.New("MOBI header too large")
	}
	return nil
}

func (f MOBI) Write(ctx context.Context, out io.Writer, doc Document) error {
	if err := f.Validate(doc.Metadata); err != nil {
		return err
	}
	if doc.Book == nil || len(doc.Book.Contents) == 0 {
		return errors.New("Book has no content")
	}
	index := indexBook(doc.Book)
	m := markup{structure: index, positions: make(map[string]int), mobi: true}
	m.WriteString(`<html><head><title>` + html.EscapeString(doc.Metadata.Title) + `</title>`)
	toc := doc.Book.TOC
	if len(toc) == 0 {
		toc = index.chapters
	}
	toc = index.mobiNavigation(toc)
	if len(toc) > 0 {
		m.WriteString(`<guide><reference type="toc" href="#contents"/></guide>`)
	}
	m.WriteString("</head><body>")
	if err := m.blocks(ctx, doc.Book.Contents); err != nil {
		return err
	}
	if len(toc) > 0 {
		m.WriteString(`<div id="contents">` + index.navigation(toc, "") + "</div>")
	}
	m.WriteString("</body></html>")
	if m.Len() > mobiTextLimit {
		return errors.New("MOBI text too large")
	}
	text := m.Bytes()
	for _, link := range m.links {
		pos, ok := m.positions[link.id]
		if !ok {
			return fmt.Errorf("Missing link target %q", link.id)
		}
		copy(text[link.start:], fmt.Sprintf("%010d", pos))
	}
	var records [][]byte
	for len(text) > 0 {
		n := min(len(text), mobiChunk)
		for n < len(text) && !utf8.RuneStart(text[n]) {
			n--
		}
		records = append(records, text[:n])
		text = text[n:]
	}
	header, err := mobiHeader(doc, index, len(records), m.Len())
	if err != nil {
		return err
	}
	records = append([][]byte{header}, records...)
	// The importer shares a 64 MiB image budget across cover and illustrations.
	var imageBytes int64
	for _, name := range index.resources {
		res := doc.Book.Resources[name]
		imageBytes += int64(len(res.Data))
		if imageBytes > mobiRecordLimit {
			return errors.New("MOBI images too large")
		}
		records = append(records, res.Data)
	}
	return palmDB(ctx, out, doc.Metadata.Title, records)
}

func mobiHeader(doc Document, index structure, textCount, textLen int) ([]byte, error) {
	header := make([]byte, 248)
	put := func(offset int, value uint32) { binary.BigEndian.PutUint32(header[offset:], value) }
	binary.BigEndian.PutUint16(header, 1)
	put(4, uint32(textLen))
	binary.BigEndian.PutUint16(header[8:], uint16(textCount))
	binary.BigEndian.PutUint16(header[10:], mobiChunk)
	copy(header[16:], "MOBI")
	put(20, 232)
	put(24, 2)
	put(28, 65001)
	put(36, 6)
	for i := 40; i <= 80; i += 4 {
		put(i, math.MaxUint32)
	}
	put(104, uint32(textCount+1))
	put(108, math.MaxUint32)
	if len(index.resources) > 0 {
		put(108, uint32(textCount+1))
	}
	put(128, 64)
	put(168, math.MaxUint32)
	binary.BigEndian.PutUint16(header[192:], 1)
	binary.BigEndian.PutUint16(header[194:], uint16(textCount))
	put(244, math.MaxUint32)
	header = append(header, "EXTH"...)
	header = append(header, make([]byte, 8)...)
	var count uint32
	field := func(tag uint32, value string) {
		count++
		header = binary.BigEndian.AppendUint32(header, tag)
		header = binary.BigEndian.AppendUint32(header, uint32(len(value)+8))
		header = append(header, value...)
	}
	for _, author := range doc.Metadata.Authors {
		field(100, author)
	}
	field(503, doc.Metadata.Title)
	if doc.Book.Language != "" {
		field(524, doc.Book.Language)
	}
	for i, name := range index.resources {
		if name == doc.Book.CoverID {
			field(201, string(binary.BigEndian.AppendUint32(nil, uint32(i))))
		}
	}
	for len(header)%4 != 0 {
		header = append(header, 0)
	}
	put(252, uint32(len(header)-248))
	put(256, count)
	put(84, uint32(len(header)))
	put(88, uint32(len(doc.Metadata.Title)))
	header = append(header, doc.Metadata.Title...)
	header = append(header, 0)
	for len(header)%4 != 0 {
		header = append(header, 0)
	}
	if len(header) > mobiHeaderLimit {
		return nil, errors.New("MOBI header too large")
	}
	return header, nil
}

func palmDB(ctx context.Context, out io.Writer, title string, records [][]byte) error {
	if len(records) > math.MaxUint16 {
		return errors.New("Too many MOBI records")
	}
	directory := make([]byte, 80+8*len(records))
	if len(title) > 31 {
		title = title[:31]
		for !utf8.ValidString(title) {
			title = title[:len(title)-1]
		}
	}
	copy(directory, title)
	copy(directory[60:], "BOOKMOBI")
	binary.BigEndian.PutUint16(directory[76:], uint16(len(records)))
	offset := uint64(len(directory))
	for i, record := range records {
		if len(record) == 0 || len(record) > mobiRecordLimit || offset+uint64(len(record)) > math.MaxUint32 {
			return errors.New("MOBI record exceeds size limit")
		}
		binary.BigEndian.PutUint32(directory[78+i*8:], uint32(offset))
		binary.BigEndian.PutUint32(directory[82+i*8:], uint32(i*2))
		offset += uint64(len(record))
	}
	if _, err := out.Write(directory); err != nil {
		return err
	}
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := io.Copy(out, bytes.NewReader(record)); err != nil {
			return err
		}
	}
	return nil
}

// The classic guide reader interprets plain labels as prose. Keep linked
// children in order, promoting them past any non-navigable grouping labels.
func (s structure) mobiNavigation(entries []book.TOCEntry) []book.TOCEntry {
	var result []book.TOCEntry
	for _, entry := range entries {
		children := s.mobiNavigation(entry.Children)
		if s.ids[entry.TargetID] == "" || strings.TrimSpace(entry.Title) == "" {
			result = append(result, children...)
			continue
		}
		entry.Children = children
		result = append(result, entry)
	}
	return result
}
