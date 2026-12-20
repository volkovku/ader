package library

import (
	"context"
	"sort"
	"strings"

	"ader/internal/book"
)

type bookSortKey struct {
	value   string
	present bool
}

func normalizedBookSortKey(value string) bookSortKey {
	normalized := normalizeWhitespace(value)
	if normalized == "" {
		return bookSortKey{}
	}
	return bookSortKey{value: strings.ToLower(normalized), present: true}
}

func authorBookSortKey(ctx context.Context, authors []string) (bookSortKey, error) {
	var builder strings.Builder
	present := false
	for _, author := range authors {
		if err := ctx.Err(); err != nil {
			return bookSortKey{}, err
		}
		name := normalizeWhitespace(author)
		if name == "" {
			continue
		}
		if present {
			builder.WriteString(", ")
		}
		builder.WriteString(name)
		present = true
	}
	if !present {
		return bookSortKey{}, nil
	}
	return bookSortKey{value: strings.ToLower(builder.String()), present: true}, nil
}

func compareBookSortKey(left, right bookSortKey) int {
	switch {
	case left.present && !right.present:
		return -1
	case !left.present && right.present:
		return 1
	case !left.present:
		return 0
	default:
		return strings.Compare(left.value, right.value)
	}
}

type bookOrderKey struct {
	order                 BookOrder
	author, series, title bookSortKey
	number                *book.SeriesNumber
	key                   string
}

func buildBookOrderKey(ctx context.Context, entry Entry, order BookOrder) (bookOrderKey, error) {
	key := bookOrderKey{order: order, key: entry.ID.Key}
	if err := ctx.Err(); err != nil {
		return bookOrderKey{}, err
	}
	author, err := authorBookSortKey(ctx, entry.Metadata.Authors)
	if err != nil {
		return bookOrderKey{}, err
	}
	key.author = author
	if err := ctx.Err(); err != nil {
		return bookOrderKey{}, err
	}
	key.series = normalizedBookSortKey(entry.Metadata.Series)
	if err := ctx.Err(); err != nil {
		return bookOrderKey{}, err
	}
	key.title = normalizedBookSortKey(entry.Metadata.Title)
	if err := ctx.Err(); err != nil {
		return bookOrderKey{}, err
	}
	key.number = entry.Metadata.SeriesNumber
	return key, nil
}

func (left bookOrderKey) compare(right bookOrderKey) int {
	var order int
	switch left.order {
	case BookOrderAuthor:
		order = compareBookSortKey(left.author, right.author)
		if order == 0 {
			order = compareBookSortKey(left.series, right.series)
		}
		if order == 0 {
			order = left.number.Compare(right.number)
		}
		if order == 0 {
			order = compareBookSortKey(left.title, right.title)
		}
	case BookOrderSeries:
		order = compareBookSortKey(left.series, right.series)
		if order == 0 {
			order = compareBookSortKey(left.author, right.author)
		}
		if order == 0 {
			order = left.number.Compare(right.number)
		}
		if order == 0 {
			order = compareBookSortKey(left.title, right.title)
		}
	case BookOrderTitle:
		order = compareBookSortKey(left.title, right.title)
		if order == 0 {
			order = compareBookSortKey(left.author, right.author)
		}
		if order == 0 {
			order = compareBookSortKey(left.series, right.series)
		}
		if order == 0 {
			order = left.number.Compare(right.number)
		}
	}
	if order != 0 {
		return order
	}
	return strings.Compare(left.key, right.key)
}

type orderedBookCandidate struct {
	offset int
	key    bookOrderKey
}

func compareOrderedBookCandidates(left, right orderedBookCandidate) int {
	if order := left.key.compare(right.key); order != 0 {
		return order
	}
	if left.offset < right.offset {
		return -1
	}
	if left.offset > right.offset {
		return 1
	}
	return 0
}

func insertOrderedBookCandidate(best []orderedBookCandidate, candidate orderedBookCandidate) []orderedBookCandidate {
	position := sort.Search(len(best), func(index int) bool {
		return compareOrderedBookCandidates(best[index], candidate) > 0
	})
	if len(best) == SearchResultLimit {
		if position >= len(best) {
			return best
		}
		copy(best[position+1:], best[position:len(best)-1])
		best[position] = candidate
		return best
	}
	best = append(best, orderedBookCandidate{})
	copy(best[position+1:], best[position:])
	best[position] = candidate
	return best
}

func sortOrderedBookCandidates(ctx context.Context, candidates []orderedBookCandidate) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(candidates) < 2 {
		return nil
	}
	buffer := make([]orderedBookCandidate, len(candidates))
	for width := 1; width < len(candidates); width *= 2 {
		if err := ctx.Err(); err != nil {
			return err
		}
		for left := 0; left < len(candidates); left += 2 * width {
			if err := ctx.Err(); err != nil {
				return err
			}
			mid := min(left+width, len(candidates))
			right := min(left+2*width, len(candidates))
			i, j, out := left, mid, left
			for i < mid && j < right {
				if out&255 == 0 {
					if err := ctx.Err(); err != nil {
						return err
					}
				}
				if compareOrderedBookCandidates(candidates[i], candidates[j]) <= 0 {
					buffer[out] = candidates[i]
					i++
				} else {
					buffer[out] = candidates[j]
					j++
				}
				out++
			}
			for i < mid {
				if out&255 == 0 {
					if err := ctx.Err(); err != nil {
						return err
					}
				}
				buffer[out] = candidates[i]
				i++
				out++
			}
			for j < right {
				if out&255 == 0 {
					if err := ctx.Err(); err != nil {
						return err
					}
				}
				buffer[out] = candidates[j]
				j++
				out++
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		copy(candidates, buffer)
	}
	return ctx.Err()
}
