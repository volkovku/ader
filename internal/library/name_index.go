package library

import (
	"context"
	"slices"
	"strings"
)

type nameGroup struct {
	name    string
	offsets []int
}

type nameIndex struct {
	groups []nameGroup
	byKey  map[string]int
	search *searchIndex
}

func buildNameIndexes(ctx context.Context, entries []Entry, span indexBuildSpan) (authors, series *nameIndex, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	authors = &nameIndex{byKey: make(map[string]int)}
	series = &nameIndex{byKey: make(map[string]int)}
	titles := make([]string, len(entries))
	seenAuthors := make(map[string]struct{})
	groupSpan := span.subspan(0, 34)
	for offset, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		titles[offset] = strings.ToLower(normalizeWhitespace(entry.Metadata.Title))
		clear(seenAuthors)
		for _, author := range entry.Metadata.Authors {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			name := normalizeWhitespace(author)
			key := strings.ToLower(name)
			if key == "" {
				continue
			}
			if _, seen := seenAuthors[key]; seen {
				continue
			}
			seenAuthors[key] = struct{}{}
			authors.add(name, key, offset, entries)
		}
		if name := normalizeWhitespace(entry.Metadata.Series); name != "" {
			series.add(name, strings.ToLower(name), offset, entries)
		}
		if err := groupSpan.advance(offset+1, len(entries)); err != nil {
			return nil, nil, err
		}
	}
	if err := groupSpan.finish(); err != nil {
		return nil, nil, err
	}

	compareTitles := func(left, right int) int {
		if order := strings.Compare(titles[left], titles[right]); order != 0 {
			return order
		}
		return strings.Compare(entries[left].ID.Key, entries[right].ID.Key)
	}
	if err := authors.finish(ctx, compareTitles, span.subspan(34, 67)); err != nil {
		return nil, nil, err
	}
	if err := series.finish(ctx, func(left, right int) int {
		if order := entries[left].Metadata.SeriesNumber.Compare(entries[right].Metadata.SeriesNumber); order != 0 {
			return order
		}
		return compareTitles(left, right)
	}, span.subspan(67, 100)); err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return authors, series, nil
}

func (index *nameIndex) add(name, key string, offset int, entries []Entry) {
	groupOffset, found := index.byKey[key]
	if !found {
		index.byKey[key] = len(index.groups)
		index.groups = append(index.groups, nameGroup{name: name, offsets: []int{offset}})
		return
	}
	group := &index.groups[groupOffset]
	group.offsets = append(group.offsets, offset)
	// Until the group is sorted, its first member supplies the display name.
	if entries[offset].ID.Key < entries[group.offsets[0]].ID.Key {
		group.name = name
		group.offsets[0], group.offsets[len(group.offsets)-1] = offset, group.offsets[0]
	}
}

func (index *nameIndex) finish(ctx context.Context, compare func(int, int) int, span indexBuildSpan) error {
	inputs := make([]searchInput, len(index.groups))
	sortSpan := span.subspan(0, 40)
	total := len(index.byKey)
	completed := 0
	for key, offset := range index.byKey {
		if err := ctx.Err(); err != nil {
			return err
		}
		slices.SortFunc(index.groups[offset].offsets, compare)
		if err := ctx.Err(); err != nil {
			return err
		}
		inputs[offset] = searchInput{entryIndex: offset, text: key, key: key}
		completed++
		if err := sortSpan.advance(completed, total); err != nil {
			return err
		}
	}
	if err := sortSpan.finish(); err != nil {
		return err
	}
	var err error
	index.search, err = buildSearchDocuments(ctx, inputs, nil, span.subspan(40, 100))
	return err
}

// SearchAuthors returns matching author names in descending relevance.
func (directory *Directory) SearchAuthors(ctx context.Context, query string) ([]string, error) {
	return directory.searchNames(ctx, query, false)
}

// SearchSeries returns matching series names in descending relevance.
func (directory *Directory) SearchSeries(ctx context.Context, query string) ([]string, error) {
	return directory.searchNames(ctx, query, true)
}

// BooksByAuthor returns the author's books in title order.
func (directory *Directory) BooksByAuthor(ctx context.Context, name string) ([]Entry, error) {
	entries, _, err := directory.FindBooks(ctx, name, BookScopeAuthor, BookOrderSource)
	return entries, err
}

// BooksBySeries returns the series' books in series number order.
func (directory *Directory) BooksBySeries(ctx context.Context, name string) ([]Entry, error) {
	entries, _, err := directory.FindBooks(ctx, name, BookScopeSeries, BookOrderSource)
	return entries, err
}

func (directory *Directory) searchNames(ctx context.Context, query string, series bool) ([]string, error) {
	parsed, err := parseSearchQuery(ctx, query)
	if err != nil {
		return nil, err
	}
	if len(parsed.terms) == 0 {
		return nil, ctx.Err()
	}
	index, err := directory.acquireIndex(ctx, directoryIndexLazy, nil)
	if err != nil {
		return nil, err
	}
	names := index.names(series)
	offsets, err := names.search.search(ctx, parsed)
	if err != nil {
		return nil, err
	}
	results := make([]string, len(offsets))
	for i, offset := range offsets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		results[i] = names.groups[offset].name
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func (index *directoryIndex) names(series bool) *nameIndex {
	if series {
		return index.series
	}
	return index.authors
}
