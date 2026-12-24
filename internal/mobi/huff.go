package mobi

import (
	"encoding/binary"
	"fmt"
)

const (
	maxDictionaryBytes = 16 << 20
	maxPhrases         = 1 << 20
	maxPhraseDepth     = 32
)

type phrase struct {
	data              []byte
	literal, visiting bool
}

type huffDictionary struct {
	prefixes     [256]uint32
	lower, upper [33]uint32
	phrases      []phrase
	expanded     int
}

func (db *database) dictionary() (*huffDictionary, error) {
	if len(db.header) < 120 {
		return nil, fmt.Errorf("missing MOBI HUFF header")
	}
	first, count := binary.BigEndian.Uint32(db.header[112:]), binary.BigEndian.Uint32(db.header[116:])
	if first <= uint32(db.textCount) || first >= uint32(db.records) || count < 2 || count > uint32(db.records)-first {
		return nil, fmt.Errorf("invalid MOBI HUFF record range")
	}
	d := new(huffDictionary)
	var total, width uint32
	remaining := int64(maxDictionaryBytes)
	for i := uint32(0); i < count; i++ {
		index := int(first + i)
		remaining -= db.offsets[index+1] - db.offsets[index]
		if remaining < 0 {
			return nil, fmt.Errorf("MOBI HUFF dictionary too large")
		}
		data, err := db.record(index)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			if err := d.readCodes(data); err != nil {
				return nil, err
			}
			continue
		}
		if len(data) < 16 || string(data[:4]) != "CDIC" || binary.BigEndian.Uint32(data[4:]) != 16 {
			return nil, fmt.Errorf("invalid MOBI CDIC header")
		}
		n, bits := binary.BigEndian.Uint32(data[8:]), binary.BigEndian.Uint32(data[12:])
		if i == 1 {
			total, width = n, bits
		}
		if n != total || bits != width || bits > 16 || n > maxPhrases || n <= uint32(len(d.phrases)) {
			return nil, fmt.Errorf("invalid MOBI CDIC count")
		}
		entries := min(1<<bits, int(n)-len(d.phrases))
		if err := d.readPhrases(data[16:], entries); err != nil {
			return nil, err
		}
	}
	if len(d.phrases) != int(total) {
		return nil, fmt.Errorf("truncated MOBI CDIC dictionary")
	}
	return d, nil
}

func (d *huffDictionary) readCodes(data []byte) error {
	if len(data) < 24 || string(data[:4]) != "HUFF" || binary.BigEndian.Uint32(data[4:]) != 24 {
		return fmt.Errorf("invalid MOBI HUFF header")
	}
	a, b := binary.BigEndian.Uint32(data[8:]), binary.BigEndian.Uint32(data[12:])
	if a < 24 || b < 24 || a+1024 < a || b+256 < b || a+1024 > uint32(len(data)) || b+256 > uint32(len(data)) {
		return fmt.Errorf("invalid MOBI HUFF table offsets")
	}
	for i := range d.prefixes {
		code := binary.BigEndian.Uint32(data[int(a)+4*i:])
		width := code & 31
		if width == 0 || width <= 8 && code&128 == 0 {
			return fmt.Errorf("invalid MOBI HUFF prefix")
		}
		d.prefixes[i] = code
	}
	for width := 1; width <= 32; width++ {
		pos := int(b) + 8*(width-1)
		d.lower[width] = binary.BigEndian.Uint32(data[pos:])
		d.upper[width] = binary.BigEndian.Uint32(data[pos+4:])
	}
	return nil
}

func (d *huffDictionary) readPhrases(data []byte, count int) error {
	if len(data) < 2*count {
		return fmt.Errorf("truncated MOBI CDIC offsets")
	}
	for i := 0; i < count; i++ {
		offset := int(binary.BigEndian.Uint16(data[2*i:]))
		if offset < 2*count || offset+2 > len(data) {
			return fmt.Errorf("invalid MOBI CDIC offset")
		}
		flags := binary.BigEndian.Uint16(data[offset:])
		end := offset + 2 + int(flags&0x7fff)
		if end > len(data) {
			return fmt.Errorf("truncated MOBI CDIC phrase")
		}
		d.phrases = append(d.phrases, phrase{data: data[offset+2 : end], literal: flags&0x8000 != 0})
	}
	return nil
}

// The first eight bits identify short codes directly. Long codes use the
// bounds for each width. Phrase numbers run downwards from the upper code.
func (d *huffDictionary) expand(data []byte, limit, depth int) ([]byte, error) {
	if depth > maxPhraseDepth {
		return nil, fmt.Errorf("MOBI CDIC nesting too deep")
	}
	var out []byte
	for bit := 0; bit < len(data)*8; {
		var window [8]byte
		copy(window[:], data[bit/8:])
		code := uint32(binary.BigEndian.Uint64(window[:]) >> (32 - bit%8))
		prefix := d.prefixes[code>>24]
		width := int(prefix & 31)
		upper := prefix >> 8
		if prefix&128 == 0 {
			for width <= 32 && code>>(32-width) < d.lower[width] {
				width++
			}
			if width > 32 {
				return nil, fmt.Errorf("invalid MOBI HUFF code")
			}
			upper = d.upper[width]
		}
		if bit+width > len(data)*8 {
			break
		}
		bit += width
		value := code >> (32 - width)
		if value > upper || upper-value >= uint32(len(d.phrases)) {
			return nil, fmt.Errorf("invalid MOBI CDIC reference")
		}
		p := &d.phrases[upper-value]
		if p.visiting {
			return nil, fmt.Errorf("cyclic MOBI CDIC phrase")
		}
		if !p.literal {
			p.visiting = true
			expanded, err := d.expand(p.data, limit, depth+1)
			if err != nil {
				return nil, err
			}
			d.expanded += len(expanded)
			if d.expanded > maxDictionaryBytes {
				return nil, fmt.Errorf("MOBI CDIC expansion too large")
			}
			p.data = expanded
			p.literal = true
			p.visiting = false
		}
		if len(p.data) > limit-len(out) {
			return nil, fmt.Errorf("MOBI HUFF expansion too large")
		}
		out = append(out, p.data...)
	}
	return out, nil
}
