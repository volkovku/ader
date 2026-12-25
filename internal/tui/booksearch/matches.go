package booksearch

import (
	"encoding/binary"
	"sort"

	"ader/internal/history"
)

// Store gaps and lengths in small blocks. Even a match per character needs
// only two bytes per occurrence, and either direction reads at most one block.
const blockSize = 128

type matchBlock struct {
	first int
	data  []byte
}

type matches struct {
	blocks     []matchBlock
	count, end int
}

func (m *matches) add(span history.Bookmark) {
	if m.count%blockSize == 0 {
		m.blocks = append(m.blocks, matchBlock{first: span.Start})
		m.end = span.Start
	}
	block := &m.blocks[len(m.blocks)-1]
	block.data = binary.AppendUvarint(block.data, uint64(span.Start-m.end))
	block.data = binary.AppendUvarint(block.data, uint64(span.End-span.Start))
	m.count++
	m.end = span.End
}

func (m matches) at(index int) history.Bookmark {
	block := m.blocks[index/blockSize]
	data := block.data
	span := history.Bookmark{End: block.first}
	for i := 0; i <= index%blockSize; i++ {
		span, data = decodeMatch(data, span.End)
	}
	return span
}

func decodeMatch(data []byte, previousEnd int) (history.Bookmark, []byte) {
	gap, n := binary.Uvarint(data)
	length, size := binary.Uvarint(data[n:])
	start := previousEnd + int(gap)
	return history.Bookmark{Start: start, End: start + int(length)}, data[n+size:]
}

// Include the preceding block in case a match starts before the first
// visible cell. Decode only intersecting blocks and stop at the right edge.
func (m matches) visible(start, end int) []history.Bookmark {
	first := sort.Search(len(m.blocks), func(i int) bool {
		return m.blocks[i].first > start
	})
	var result []history.Bookmark
	for _, block := range m.blocks[max(0, first-1):] {
		data, previousEnd := block.data, block.first
		for len(data) > 0 {
			var span history.Bookmark
			span, data = decodeMatch(data, previousEnd)
			if span.Start >= end {
				return result
			}
			if span.End > start {
				result = append(result, span)
			}
			previousEnd = span.End
		}
	}
	return result
}

func (m matches) firstAt(offset int) int {
	index := sort.Search(m.count, func(i int) bool {
		return m.at(i).Start >= offset
	})
	return index % m.count
}
