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

func buildNameIndexes(ctx context.Context, entries []Entry) (authors, series *nameIndex, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	authors = &nameIndex{byKey: make(map[string]int)}
	series = &nameIndex{byKey: make(map[string]int)}
	titles := make([]string, len(entries))
	seenAuthors := make(map[string]struct{})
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
	}

	compareTitles := func(left, right int) int {
		if order := strings.Compare(titles[left], titles[right]); order != 0 {
			return order
		}
		return strings.Compare(entries[left].ID.Key, entries[right].ID.Key)
	}
	if err := authors.finish(ctx, compareTitles); err != nil {
		return nil, nil, err
	}
	if err := series.finish(ctx, func(left, right int) int {
		if order := entries[left].Metadata.SeriesNumber.Compare(entries[right].Metadata.SeriesNumber); order != 0 {
			return order
		}
		return compareTitles(left, right)
	}); err != nil {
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

func (index *nameIndex) finish(ctx context.Context, compare func(int, int) int) error {
	inputs := make([]searchInput, len(index.groups))
	for key, offset := range index.byKey {
		if err := ctx.Err(); err != nil {
			return err
		}
		slices.SortFunc(index.groups[offset].offsets, compare)
		if err := ctx.Err(); err != nil {
			return err
		}
		inputs[offset] = searchInput{entryIndex: offset, text: key, key: key}
	}
	var err error
	index.search, err = buildSearchDocuments(ctx, inputs, nil)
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
	return directory.booksByName(ctx, name, false)
}

// BooksBySeries returns the series' books in series number order.
func (directory *Directory) BooksBySeries(ctx context.Context, name string) ([]Entry, error) {
	return directory.booksByName(ctx, name, true)
}

func (directory *Directory) searchNames(ctx context.Context, query string, series bool) ([]string, error) {
	parsed, err := parseSearchQuery(ctx, query)
	if err != nil {
		return nil, err
	}
	if len(parsed.terms) == 0 {
		return nil, ctx.Err()
	}
	index, err := directory.acquireIndex(ctx, false, nil)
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

func (directory *Directory) booksByName(ctx context.Context, name string, series bool) ([]Entry, error) {
	index, key, err := directory.acquireIndexForName(ctx, name)
	if err != nil || key == "" {
		return nil, err
	}
	names := index.names(series)
	offset, found := names.byKey[key]
	if !found {
		return nil, ctx.Err()
	}
	return index.cloneEntries(ctx, names.groups[offset].offsets)
}

func (directory *Directory) acquireIndexForName(ctx context.Context, name string) (*directoryIndex, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	key := strings.ToLower(normalizeWhitespace(name))
	if key == "" {
		return nil, "", ctx.Err()
	}
	index, err := directory.acquireIndex(ctx, false, nil)
	return index, key, err
}

func (index *directoryIndex) names(series bool) *nameIndex {
	if series {
		return index.series
	}
	return index.authors
}
