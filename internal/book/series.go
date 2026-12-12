package book

import (
	"cmp"
	"math/big"
	"strings"
)

// SeriesNumber retains the printed number and its numeric sort order.
// EPUB collection positions use one integer per level. Legacy series indices
// use a single number, which can have a fractional part.
type SeriesNumber struct {
	text  string
	parts []*big.Rat
}

func ParseSeriesNumber(text string, hierarchical bool) *SeriesNumber {
	text = strings.TrimSpace(text)
	values := []string{text}
	if hierarchical {
		values = strings.Split(text, ".")
	}
	number := &SeriesNumber{text: text}
	for _, value := range values {
		if strings.IndexFunc(value, func(ch rune) bool {
			return (ch < '0' || ch > '9') && (hierarchical || !strings.ContainsRune("+.-", ch))
		}) >= 0 {
			return nil
		}
		part, ok := new(big.Rat).SetString(value)
		if !ok {
			return nil
		}
		number.parts = append(number.parts, part)
	}
	return number
}

func (n *SeriesNumber) String() string { return n.text }

// Compare orders numbered books before books without a number.
func (n *SeriesNumber) Compare(other *SeriesNumber) int {
	switch {
	case n == nil && other == nil:
		return 0
	case n == nil:
		return 1
	case other == nil:
		return -1
	}
	for i := 0; i < min(len(n.parts), len(other.parts)); i++ {
		if order := n.parts[i].Cmp(other.parts[i]); order != 0 {
			return order
		}
	}
	return cmp.Compare(len(n.parts), len(other.parts))
}
