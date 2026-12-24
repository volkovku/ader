package mobi

import (
	"encoding/binary"
	"math/bits"
	"strings"

	"ader/internal/book"
)

type indexTag struct {
	tag, mask       byte
	values, control int
}

type point struct {
	offset, label uint32
	depth, parent int
}

const maxIndexBytes = 16 << 20

// NCX is optional. Reject a malformed index as a unit and try HTML navigation.
func (db *database) index() []book.TOCEntry {
	if len(db.header) < 248 {
		return nil
	}
	first := binary.BigEndian.Uint32(db.header[244:])
	if first <= uint32(db.textCount) || first >= uint32(db.records) {
		return nil
	}
	meta, err := db.record(int(first))
	if err != nil || len(meta) < 56 || string(meta[:4]) != "INDX" {
		return nil
	}
	start := binary.BigEndian.Uint32(meta[4:])
	if start < 56 || start > uint32(len(meta)) {
		return nil
	}
	tags, controls := readTags(meta[start:])
	if len(tags) == 0 {
		return nil
	}
	count, total, stringsCount := binary.BigEndian.Uint32(meta[24:]), binary.BigEndian.Uint32(meta[36:]), binary.BigEndian.Uint32(meta[52:])
	remaining := uint32(db.records) - first - 1
	if count == 0 || count > remaining || stringsCount > remaining-count || total > 100000 {
		return nil
	}
	var points []point
	var labels [][]byte
	budget := maxIndexBytes
	for i := uint32(0); i < count+stringsCount; i++ {
		index := int(first + 1 + i)
		size := db.offsets[index+1] - db.offsets[index]
		if size > int64(budget) {
			return nil
		}
		budget -= int(size)
		data, err := db.record(index)
		if err != nil {
			return nil
		}
		if i >= count {
			labels = append(labels, data)
			continue
		}
		entries := readEntries(data, tags, controls)
		if len(entries) == 0 || len(entries) > int(total)-len(points) {
			return nil
		}
		points = append(points, entries...)
	}
	if len(points) != int(total) {
		return nil
	}
	encoding := binary.BigEndian.Uint32(meta[28:])
	if encoding != 1252 && encoding != 65001 {
		encoding = db.encoding
	}
	return indexTree(points, labels, encoding)
}

func readTags(data []byte) ([]indexTag, int) {
	if len(data) < 12 || string(data[:4]) != "TAGX" {
		return nil, 0
	}
	length, controls := binary.BigEndian.Uint32(data[4:]), binary.BigEndian.Uint32(data[8:])
	if length < 12 || length > uint32(len(data)) || length%4 != 0 || length > 1024 || controls == 0 || controls > 32 {
		return nil, 0
	}
	var tags []indexTag
	control := 0
	for pos := 12; pos < int(length); pos += 4 {
		field := data[pos : pos+4]
		if field[3] == 1 {
			control++
			continue
		}
		if control >= int(controls) || field[2] == 0 || field[1] == 0 {
			return nil, 0
		}
		tags = append(tags, indexTag{field[0], field[2], int(field[1]), control})
	}
	return tags, int(controls)
}

func readEntries(data []byte, tags []indexTag, controls int) []point {
	if len(data) < 28 || string(data[:4]) != "INDX" {
		return nil
	}
	header, end, count := binary.BigEndian.Uint32(data[4:]), binary.BigEndian.Uint32(data[20:]), binary.BigEndian.Uint32(data[24:])
	if header < 28 || header > end || end > uint32(len(data)) || len(data)-int(end) < 4 || count > uint32((len(data)-int(end)-4)/2) || string(data[end:end+4]) != "IDXT" {
		return nil
	}
	offsets := data[end+4:]
	var entries []point
	for i := 0; i < int(count); i++ {
		start := int(binary.BigEndian.Uint16(offsets[i*2:]))
		stop := int(end)
		if i+1 < int(count) {
			stop = int(binary.BigEndian.Uint16(offsets[i*2+2:]))
		}
		if start < int(header) || start >= stop || stop > int(end) {
			return nil
		}
		entry, ok := readPoint(data[start:stop], tags, controls)
		if !ok {
			return nil
		}
		entries = append(entries, entry)
	}
	return entries
}

// Each entry begins with a length-prefixed key and its control bytes. A
// saturated multi-bit field stores a byte count ahead of the tag values.
func readPoint(data []byte, tags []indexTag, controls int) (point, bool) {
	start := 1 + int(data[0])
	if start+controls > len(data) {
		return point{}, false
	}
	flags := data[start : start+controls]
	data = data[start+controls:]
	type field struct {
		tag         byte
		count, size int
	}
	var fields []field
	for _, tag := range tags {
		value := flags[tag.control] & tag.mask
		if value == 0 {
			continue
		}
		f := field{tag: tag.tag, count: int(value>>bits.TrailingZeros8(tag.mask)) * tag.values}
		if value == tag.mask && bits.OnesCount8(tag.mask) > 1 {
			size, n := variable(data)
			if n == 0 || size > uint32(len(data)-n) {
				return point{}, false
			}
			data = data[n:]
			f.size = int(size)
		}
		fields = append(fields, f)
	}
	p := point{offset: 0xffffffff, label: 0xffffffff, parent: -1}
	for _, f := range fields {
		values := data
		if f.size > 0 {
			if f.size > len(data) {
				return point{}, false
			}
			values = data[:f.size]
		}
		for i := 0; i < f.count || f.size > 0; i++ {
			if f.size > 0 && len(values) == 0 {
				break
			}
			v, n := variable(values)
			if n == 0 {
				return point{}, false
			}
			values = values[n:]
			data = data[n:]
			if i != 0 {
				continue
			}
			switch f.tag {
			case 1:
				p.offset = v
			case 3:
				p.label = v
			case 4:
				if v > 64 {
					return point{}, false
				}
				p.depth = int(v)
			case 21:
				if v > 100000 {
					return point{}, false
				}
				p.parent = int(v)
			}
		}
	}
	return p, true
}

func variable(data []byte) (uint32, int) {
	var value uint32
	for i, b := range data {
		if i == 5 || value > 0xffffffff>>7 {
			return 0, 0
		}
		value = value<<7 | uint32(b&127)
		if b&128 != 0 {
			return value, i + 1
		}
	}
	return 0, 0
}

func indexTree(points []point, labels [][]byte, encoding uint32) []book.TOCEntry {
	var roots []book.TOCEntry
	var stack []*book.TOCEntry
	budget := uint32(maxIndexBytes)
	for i, p := range points {
		record, offset := p.label>>16, p.label&0xffff
		if record >= uint32(len(labels)) || offset >= uint32(len(labels[record])) || p.depth > len(stack) || p.parent >= i {
			return nil
		}
		data := labels[record][offset:]
		size, n := variable(data)
		if n == 0 || size > uint32(len(data)-n) || size > budget {
			return nil
		}
		budget -= size
		title, err := decode(data[n:n+int(size)], encoding)
		if err != nil {
			return nil
		}
		entry := book.TOCEntry{Title: strings.Join(strings.Fields(title), " "), TargetID: positionID(int(p.offset))}
		stack = stack[:p.depth]
		list := &roots
		if p.depth > 0 {
			list = &stack[p.depth-1].Children
		}
		*list = append(*list, entry)
		stack = append(stack, &(*list)[len(*list)-1])
	}
	return roots
}
