package mobi

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

func (db *database) text() (string, error) {
	compression := binary.BigEndian.Uint16(db.header)
	var dictionary *huffDictionary
	switch compression {
	case 1, 2:
	case 17480:
		var err error
		dictionary, err = db.dictionary()
		if err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("unsupported MOBI compression %d", compression)
	}
	flags := uint16(0)
	if len(db.header) >= 244 {
		flags = binary.BigEndian.Uint16(db.header[242:])
	}
	limit := int(binary.BigEndian.Uint16(db.header[10:]))
	if limit == 0 {
		return "", fmt.Errorf("invalid MOBI text record size")
	}
	var text bytes.Buffer
	for i := 1; i <= db.textCount; i++ {
		data, err := db.record(i)
		if err != nil {
			return "", err
		}
		data, err = stripTrailers(data, flags)
		if err != nil {
			return "", fmt.Errorf("MOBI text record %d: %w", i, err)
		}
		switch compression {
		case 2:
			data, err = palmDOC(data, limit)
		case 17480:
			data, err = dictionary.expand(data, limit, 0)
		}
		if err != nil {
			return "", fmt.Errorf("MOBI text record %d: %w", i, err)
		}
		if len(data) > limit || len(data) > maxText-text.Len() {
			return "", fmt.Errorf("MOBI text record %d too large", i)
		}
		text.Write(data)
	}
	if text.Len() < db.textLength {
		return "", fmt.Errorf("truncated MOBI text")
	}
	return string(text.Bytes()[:db.textLength]), nil
}

// The high flags describe entries ending in a backwards variable-length size.
// The low flag describes a repeated UTF-8 suffix, stored outside compression.
func stripTrailers(data []byte, flags uint16) ([]byte, error) {
	for entries := flags >> 1; entries != 0; entries >>= 1 {
		if entries&1 == 0 {
			continue
		}
		size := 0
		for i := 0; ; i++ {
			if i == 4 || i >= len(data) {
				return nil, fmt.Errorf("truncated trailer")
			}
			b := data[len(data)-1-i]
			size |= int(b&127) << (7 * i)
			if b&128 != 0 {
				if size < i+1 || size > len(data) {
					return nil, fmt.Errorf("invalid trailer size")
				}
				data = data[:len(data)-size]
				break
			}
		}
	}
	if flags&1 != 0 {
		if len(data) == 0 {
			return nil, fmt.Errorf("missing character overlap")
		}
		size := int(data[len(data)-1]&3) + 1
		if size > len(data) {
			return nil, fmt.Errorf("truncated character overlap")
		}
		data = data[:len(data)-size]
	}
	return data, nil
}

func palmDOC(data []byte, limit int) ([]byte, error) {
	var out []byte
	for len(data) > 0 {
		b := data[0]
		data = data[1:]
		switch {
		case b == 0 || b >= 9 && b < 128:
			out = append(out, b)
		case b <= 8:
			if int(b) > len(data) {
				return nil, fmt.Errorf("truncated PalmDOC literal")
			}
			out = append(out, data[:b]...)
			data = data[b:]
		case b >= 192:
			out = append(out, ' ', b^128)
		default:
			if len(data) == 0 {
				return nil, fmt.Errorf("truncated PalmDOC reference")
			}
			pair := int(b&63)<<8 | int(data[0])
			data = data[1:]
			distance := pair >> 3
			if distance == 0 || distance > len(out) {
				return nil, fmt.Errorf("invalid PalmDOC distance")
			}
			for n := pair&7 + 3; n > 0; n-- {
				out = append(out, out[len(out)-distance])
			}
		}
		if len(out) > limit {
			return nil, fmt.Errorf("PalmDOC record too large")
		}
	}
	return out, nil
}
