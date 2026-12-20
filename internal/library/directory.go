package library

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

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

type directoryIndexMode uint8

const (
	directoryIndexLazy directoryIndexMode = iota
	directoryIndexRefresh
	directoryIndexUseINPXCache
)

type directoryIndex struct {
	status          IndexStatus
	entries         []Entry
	keys            map[string]bool
	search          *searchIndex
	titles          *searchIndex
	authors, series *nameIndex
	inpxHashes      map[string]inpxDigest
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
	entries, _, err := directory.FindBooks(ctx, query, BookScopeAll, BookOrderSource)
	return entries, err
}

// SearchTitles returns the most relevant matches for query among metadata titles.
func (directory *Directory) SearchTitles(ctx context.Context, query string) ([]Entry, error) {
	entries, _, err := directory.FindBooks(ctx, query, BookScopeTitle, BookOrderSource)
	return entries, err
}

// FindBooks returns matching books in the requested order.
func (directory *Directory) FindBooks(ctx context.Context, text string, scope BookScope, order BookOrder) ([]Entry, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	switch scope {
	case BookScopeAuthor, BookScopeSeries:
		key := strings.ToLower(normalizeWhitespace(text))
		if key == "" {
			return nil, 0, ctx.Err()
		}
		index, err := directory.acquireIndex(ctx, directoryIndexLazy, nil)
		if err != nil {
			return nil, 0, err
		}
		names := index.names(scope == BookScopeSeries)
		groupOffset, found := names.byKey[key]
		if !found {
			return nil, 0, ctx.Err()
		}
		offsets := names.groups[groupOffset].offsets
		if order == BookOrderSource {
			entries, err := index.cloneEntries(ctx, offsets)
			return entries, len(entries), err
		}
		candidates := make([]orderedBookCandidate, 0, len(offsets))
		for _, entryOffset := range offsets {
			if err := ctx.Err(); err != nil {
				return nil, 0, err
			}
			entry := index.entries[entryOffset]
			entryKey, err := buildBookOrderKey(ctx, entry, order)
			if err != nil {
				return nil, 0, err
			}
			candidates = append(candidates, orderedBookCandidate{offset: entryOffset, key: entryKey})
		}
		if err := sortOrderedBookCandidates(ctx, candidates); err != nil {
			return nil, 0, err
		}
		sortedOffsets := make([]int, len(candidates))
		for i, candidate := range candidates {
			if i&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, 0, err
				}
			}
			sortedOffsets[i] = candidate.offset
		}
		entries, err := index.cloneEntries(ctx, sortedOffsets)
		return entries, len(entries), err
	default:
		parsed, err := parseSearchQuery(ctx, text)
		if err != nil {
			return nil, 0, err
		}
		if len(parsed.terms) == 0 {
			return nil, 0, ctx.Err()
		}
		index, err := directory.acquireIndex(ctx, directoryIndexLazy, nil)
		if err != nil {
			return nil, 0, err
		}
		search := index.search
		if scope == BookScopeTitle {
			search = index.titles
		}
		offsets, total, err := search.searchOrdered(ctx, parsed, index.entries, order)
		if err != nil {
			return nil, 0, err
		}
		entries, err := index.cloneEntries(ctx, offsets)
		if err != nil {
			return nil, 0, err
		}
		return entries, total, nil
	}
}

// FindGroupBooks searches for books within the exact author or series group.
func (directory *Directory) FindGroupBooks(ctx context.Context, query, name string, scope BookScope, order BookOrder) ([]Entry, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if scope != BookScopeAuthor && scope != BookScopeSeries {
		return nil, 0, ctx.Err()
	}
	parsed, err := parseSearchQuery(ctx, query)
	if err != nil {
		return nil, 0, err
	}
	if len(parsed.terms) == 0 {
		return nil, 0, ctx.Err()
	}
	key := strings.ToLower(normalizeWhitespace(name))
	if key == "" {
		return nil, 0, ctx.Err()
	}
	index, err := directory.acquireIndex(ctx, directoryIndexLazy, nil)
	if err != nil {
		return nil, 0, err
	}
	names := index.names(scope == BookScopeSeries)
	groupOffset, found := names.byKey[key]
	if !found {
		return nil, 0, ctx.Err()
	}
	offsets := names.groups[groupOffset].offsets
	members := make(map[int]struct{}, len(offsets))
	for _, offset := range offsets {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		members[offset] = struct{}{}
	}
	offsets, total, err := index.search.searchWithOrder(ctx, parsed, index.entries, order, members)
	if err != nil {
		return nil, 0, err
	}
	entries, err := index.cloneEntries(ctx, offsets)
	if err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}

func (index *directoryIndex) cloneEntries(ctx context.Context, offsets []int) ([]Entry, error) {
	results := make([]Entry, 0, len(offsets))
	for _, offset := range offsets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry := index.entries[offset]
		entry.Metadata = cloneMetadata(entry.Metadata)
		results = append(results, entry)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

// OpenWithLocation loads the book corresponding to id and returns its location.
func (directory *Directory) OpenWithLocation(ctx context.Context, id EntryID) (*book.Book, book.Location, error) {
	if err := ctx.Err(); err != nil {
		return nil, book.Location{}, err
	}
	notFound := func() error {
		return fmt.Errorf("%w: source %q, key %q", ErrEntryNotFound, id.Source, id.Key)
	}
	if id.Source != directory.id || id.Key == "" {
		return nil, book.Location{}, notFound()
	}
	index, err := directory.acquireIndex(ctx, directoryIndexLazy, nil)
	if err != nil {
		return nil, book.Location{}, err
	}
	inferredVolume, found := index.keys[id.Key]
	if err := ctx.Err(); err != nil {
		return nil, book.Location{}, err
	}
	if !found {
		return nil, book.Location{}, notFound()
	}
	if index.status.INPX {
		pathPart, member, _ := strings.Cut(id.Key, "\x00")
		opened, location, err := directory.openINPX(ctx, book.Location{Path: pathPart, Member: member}, inferredVolume)
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, book.Location{}, contextErr
		}
		if err != nil {
			return nil, book.Location{}, err
		}
		return opened, location, nil
	}
	path := filepath.Join(directory.root, filepath.FromSlash(id.Key))
	opened, err := directory.reader.Open(path)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, book.Location{}, contextErr
	}
	if err != nil {
		return nil, book.Location{}, fmt.Errorf("open library entry %q: %w", id.Key, err)
	}
	return opened, book.Location{Path: path}, nil
}

// Open loads the book corresponding to id.
func (directory *Directory) Open(ctx context.Context, id EntryID) (*book.Book, error) {
	opened, _, err := directory.OpenWithLocation(ctx, id)
	return opened, err
}

// Reindex refreshes the directory index.
func (directory *Directory) Reindex(ctx context.Context) error {
	_, err := directory.acquireIndex(ctx, directoryIndexRefresh, nil)
	return err
}

func (directory *Directory) ReindexWithProgress(ctx context.Context, report func(IndexProgress)) error {
	_, err := directory.acquireIndex(ctx, directoryIndexRefresh, report)
	return err
}

func (directory *Directory) PrepareWithProgress(ctx context.Context, report func(IndexProgress)) error {
	_, err := directory.acquireIndex(ctx, directoryIndexUseINPXCache, report)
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

func (directory *Directory) acquireIndex(ctx context.Context, mode directoryIndexMode, report func(IndexProgress)) (*directoryIndex, error) {
	for {
		directory.mu.Lock()
		if err := ctx.Err(); err != nil {
			directory.mu.Unlock()
			return nil, err
		}
		if mode == directoryIndexLazy && directory.index != nil {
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
		var cached *directoryIndex
		if mode == directoryIndexUseINPXCache {
			cached = directory.index
		}
		directory.mu.Unlock()

		index, err := directory.scan(ctx, cached, report)

		directory.mu.Lock()
		if contextErr := ctx.Err(); contextErr != nil {
			err = contextErr
		}
		hit := err == nil && cached != nil && index == cached
		if err == nil && !hit {
			index.status.IndexedAt = time.Now().UTC()
			directory.index = index
		}
		close(directory.indexing)
		directory.indexing = nil
		directory.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if !hit && report != nil && index.status.INPX {
			report(IndexProgress{Stage: IndexBuilding, Percent: 100})
		}
		return index, nil
	}
}

func (directory *Directory) scan(ctx context.Context, cached *directoryIndex, report func(IndexProgress)) (*directoryIndex, error) {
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

	direct, err := os.ReadDir(directory.root)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if err != nil {
		return nil, fmt.Errorf("read library directory %q: %w", directory.root, err)
	}
	var inpxFiles []string
	for _, entry := range direct {
		if entry.Type().IsRegular() && strings.EqualFold(filepath.Ext(entry.Name()), ".inpx") {
			inpxFiles = append(inpxFiles, entry.Name())
		}
	}
	slices.Sort(inpxFiles)

	var buffer []byte
	if len(inpxFiles) != 0 {
		buffer = make([]byte, inpxHashBufferSize)
		if cached != nil && cached.status.INPX && cached.inpxHashes != nil {
			matched, err := directory.matchesINPX(ctx, inpxFiles, cached.inpxHashes, buffer)
			if err != nil {
				return nil, err
			}
			if matched {
				return cached, nil
			}
		}
	}

	index := &directoryIndex{keys: make(map[string]bool)}
	span := indexBuildSpan{}
	if len(inpxFiles) != 0 {
		if err := directory.scanINPX(ctx, inpxFiles, index, report, buffer); err != nil {
			return nil, err
		}
		if report != nil && len(index.entries) > 0 {
			progress := &indexBuildProgress{ctx: ctx, report: report, last: 0}
			span = indexBuildSpan{progress: progress, start: 0, end: 100}
		}
	} else {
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

			index.keys[key] = false
			index.entries = append(index.entries, Entry{
				ID:       EntryID{Source: directory.id, Key: key},
				Metadata: cloneMetadata(metadata),
			})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk library directory %q: %w", directory.root, err)
		}
	}
	if err := finalizeDirectoryIndex(ctx, index, span); err != nil {
		return nil, err
	}
	return index, nil
}

func finalizeDirectoryIndex(ctx context.Context, index *directoryIndex, span indexBuildSpan) error {
	type seriesStats struct {
		count  int
		digits int
	}
	series := make(map[string]seriesStats)
	statsSpan := span.subspan(0, 5)
	for offset := range index.entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		metadata := index.entries[offset].Metadata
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
		if err := statsSpan.advance(offset+1, len(index.entries)); err != nil {
			return err
		}
	}
	if err := statsSpan.finish(); err != nil {
		return err
	}
	widthsSpan := span.subspan(5, 10)
	for offset := range index.entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		item := &index.entries[offset]
		if stats, ok := series[seriesKey(item.Metadata.Series)]; ok {
			item.seriesWidth = max(stats.digits, len(strconv.Itoa(stats.count)))
		}
		if err := widthsSpan.advance(offset+1, len(index.entries)); err != nil {
			return err
		}
	}
	if err := widthsSpan.finish(); err != nil {
		return err
	}
	var err error
	index.search, err = buildSearchIndex(ctx, index.entries, span.subspan(10, 45))
	if err != nil {
		return err
	}
	index.titles, err = buildTitleSearchIndex(ctx, index.entries, span.subspan(45, 75))
	if err != nil {
		return err
	}
	index.authors, index.series, err = buildNameIndexes(ctx, index.entries, span.subspan(75, 99))
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	index.status.BookCount = len(index.entries)
	index.status.Indexed = true
	return nil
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
