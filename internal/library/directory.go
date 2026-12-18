package library

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/bookfile"
)

type directoryBookReader interface {
	ReadMetadata(path string) (book.Metadata, error)
	Open(path string) (*book.Book, error)
}

// Directory is a library indexed from a directory of books.
type Directory struct {
	root   string
	id     SourceID
	reader directoryBookReader

	mu       sync.Mutex
	index    *directoryIndex
	indexing chan struct{}
}

type directoryIndex struct {
	status  IndexStatus
	entries []directoryEntry
	keys    map[string]struct{}
}

type directoryEntry struct {
	entry Entry
	text  string
}

type fileBookReader struct{}

func (fileBookReader) ReadMetadata(path string) (book.Metadata, error) {
	return bookfile.ReadMetadata(path)
}

func (fileBookReader) Open(path string) (*book.Book, error) {
	return bookfile.Open(path)
}

// NewDirectory constructs a library for root.
func NewDirectory(root string) (*Directory, error) {
	if root == "" {
		return nil, fmt.Errorf("%w: empty root", ErrInvalidDirectory)
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve library directory %q: %w", root, err)
	}
	return &Directory{root: absolute, id: SourceID("directory:" + absolute), reader: fileBookReader{}}, nil
}

// ID returns the source identity.
func (directory *Directory) ID() SourceID {
	return directory.id
}

// Search returns the most relevant matches for query.
func (directory *Directory) Search(ctx context.Context, query string) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query = strings.ToLower(normalizeWhitespace(query))
	if query == "" {
		return nil, ctx.Err()
	}
	index, err := directory.acquireIndex(ctx, false)
	if err != nil {
		return nil, err
	}
	terms := strings.Fields(query)
	matches := make([]searchMatch, 0, SearchResultLimit)
	for _, entry := range index.entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		match, ok := matchEntry(entry, query, terms)
		if !ok {
			continue
		}
		position := sort.Search(len(matches), func(i int) bool {
			return match.less(matches[i])
		})
		if position == SearchResultLimit {
			continue
		}
		if len(matches) < SearchResultLimit {
			matches = append(matches, searchMatch{})
		}
		copy(matches[position+1:], matches[position:])
		matches[position] = match
	}
	results := make([]Entry, 0, len(matches))
	for _, match := range matches {
		entry := match.entry.entry
		entry.Metadata = cloneMetadata(entry.Metadata)
		results = append(results, entry)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

// Open loads the book corresponding to id.
func (directory *Directory) Open(ctx context.Context, id EntryID) (*book.Book, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	notFound := func() error {
		return fmt.Errorf("%w: source %q, key %q", ErrEntryNotFound, id.Source, id.Key)
	}
	if id.Source != directory.id || id.Key == "" {
		return nil, notFound()
	}
	index, err := directory.acquireIndex(ctx, false)
	if err != nil {
		return nil, err
	}
	_, found := index.keys[id.Key]
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, notFound()
	}
	opened, err := directory.reader.Open(filepath.Join(directory.root, filepath.FromSlash(id.Key)))
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if err != nil {
		return nil, fmt.Errorf("open library entry %q: %w", id.Key, err)
	}
	return opened, nil
}

// Reindex refreshes the directory index.
func (directory *Directory) Reindex(ctx context.Context) error {
	_, err := directory.acquireIndex(ctx, true)
	return err
}

// Status returns the current index status.
func (directory *Directory) Status() IndexStatus {
	directory.mu.Lock()
	defer directory.mu.Unlock()
	if directory.index == nil {
		return IndexStatus{}
	}
	return directory.index.status
}

func (directory *Directory) acquireIndex(ctx context.Context, refresh bool) (*directoryIndex, error) {
	for {
		directory.mu.Lock()
		if err := ctx.Err(); err != nil {
			directory.mu.Unlock()
			return nil, err
		}
		if !refresh && directory.index != nil {
			index := directory.index
			directory.mu.Unlock()
			return index, nil
		}
		if pending := directory.indexing; pending != nil {
			directory.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-pending:
				continue
			}
		}
		directory.indexing = make(chan struct{})
		directory.mu.Unlock()

		index, err := directory.scan(ctx)

		directory.mu.Lock()
		if contextErr := ctx.Err(); contextErr != nil {
			err = contextErr
		}
		if err == nil {
			index.status.IndexedAt = time.Now().UTC()
			directory.index = index
		}
		close(directory.indexing)
		directory.indexing = nil
		directory.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return index, nil
	}
}

func (directory *Directory) scan(ctx context.Context) (*directoryIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(directory.root)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if err != nil {
		return nil, fmt.Errorf("stat library directory %q: %w", directory.root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %q is not a directory", ErrInvalidDirectory, directory.root)
	}

	type seriesStats struct {
		count  int
		digits int
	}
	series := make(map[string]seriesStats)
	index := &directoryIndex{keys: make(map[string]struct{})}
	err = fs.WalkDir(os.DirFS(directory.root), ".", func(key string, file fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if !file.Type().IsRegular() || bookfile.Format(key) == "" {
			return nil
		}
		metadata, err := directory.reader.ReadMetadata(filepath.Join(directory.root, filepath.FromSlash(key)))
		if contextErr := ctx.Err(); contextErr != nil {
			return contextErr
		}
		if err != nil {
			return nil
		}

		index.keys[key] = struct{}{}
		index.entries = append(index.entries, directoryEntry{entry: Entry{
			ID:       EntryID{Source: directory.id, Key: key},
			Metadata: cloneMetadata(metadata),
		}})
		if name := seriesKey(metadata.Series); name != "" {
			stats := series[name]
			stats.count++
			if metadata.SeriesNumber != nil {
				number := metadata.SeriesNumber.String()
				if isASCIINumber(number) {
					stats.digits = max(stats.digits, len(number))
				}
			}
			series[name] = stats
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk library directory %q: %w", directory.root, err)
	}
	for i := range index.entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		item := &index.entries[i]
		if stats, ok := series[seriesKey(item.entry.Metadata.Series)]; ok {
			item.entry.seriesWidth = max(stats.digits, len(strconv.Itoa(stats.count)))
		}
		item.text = strings.ToLower(item.entry.SearchText())
	}
	index.status = IndexStatus{Indexed: true, BookCount: len(index.entries)}
	return index, nil
}

func seriesKey(name string) string {
	return strings.ToLower(normalizeWhitespace(name))
}

func cloneMetadata(metadata book.Metadata) book.Metadata {
	metadata.Authors = slices.Clone(metadata.Authors)
	if metadata.SeriesNumber != nil {
		number := *metadata.SeriesNumber
		metadata.SeriesNumber = &number
	}
	return metadata
}

type searchMatch struct {
	entry directoryEntry
	rank  int
	skips int
}

func (match searchMatch) less(other searchMatch) bool {
	switch {
	case match.rank != other.rank:
		return match.rank < other.rank
	case match.skips != other.skips:
		return match.skips < other.skips
	case match.entry.text != other.entry.text:
		return match.entry.text < other.entry.text
	default:
		return match.entry.entry.ID.Key < other.entry.entry.ID.Key
	}
}

func matchEntry(entry directoryEntry, query string, terms []string) (searchMatch, bool) {
	match := searchMatch{entry: entry}
	switch {
	case entry.text == "":
		return searchMatch{}, false
	case entry.text == query:
		return match, true
	case strings.Contains(entry.text, query):
		match.rank = 1
		return match, true
	}

	match.rank = 2
	for _, term := range terms {
		if strings.Contains(entry.text, term) {
			continue
		}
		skips, found := subsequenceSkips(entry.text, term)
		if !found {
			return searchMatch{}, false
		}
		match.skips += skips
	}
	return match, true
}

func subsequenceSkips(text, term string) (int, bool) {
	next, size := utf8.DecodeRuneInString(term)
	skips := 0
	started := false
	for _, char := range text {
		if char == next {
			started = true
			term = term[size:]
			if term == "" {
				return skips, true
			}
			next, size = utf8.DecodeRuneInString(term)
		} else if started {
			skips++
		}
	}
	return 0, false
}
