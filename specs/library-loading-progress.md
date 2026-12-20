# INPX loading progress and animated highlight

## 1. Context and locked assumptions

Extend [Library loading](library-loading.md). While loading a registered INPX library, show how much eligible table data has been read, then show a separate percentage while building the search snapshot. The reading percentage measures bytes; the indexing percentage measures completed construction work by pass and does not estimate time. Both stages keep the spinner and theme-accent sweep. Ordinary directories still show `Loading`. Input, warnings, cancellation and errors are unchanged.

## 2. Package layout and contracts

Module `ader`. In package `ader/internal/library`, add to `internal/library/contracts.go` and `internal/library/directory.go`:

```go
type IndexStage uint8

const (
    IndexReadingINPX IndexStage = iota + 1
    IndexBuilding
)

type IndexProgress struct {
    Stage   IndexStage
    Percent uint8 // Stage-local percentage, from 0 to 100 inclusive.
}

func (directory *Directory) ReindexWithProgress(ctx context.Context, report func(IndexProgress)) error
func (directory *Directory) acquireIndex(ctx context.Context, refresh bool, report func(IndexProgress)) (*directoryIndex, error)
func (directory *Directory) scan(ctx context.Context, report func(IndexProgress)) (*directoryIndex, error)
```

Callbacks are optional and synchronous, owned by that refresh only. Invoke them without `directory.mu` held. They must return promptly and must not wait for the in-flight snapshot. The existing `Library` interface, `Directory.Reindex`, search, and status remain unchanged. Lazy operations pass nil to `acquireIndex`, including the caller in `internal/library/name_index.go`.

Construction uses an optional tracker local to one refresh. Add the following internals in `internal/library/index_progress.go`; the zero span disables reporting:

```go
type indexBuildProgress struct {
    ctx    context.Context
    report func(IndexProgress)
    last   uint8
}

type indexBuildSpan struct {
    progress   *indexBuildProgress
    start, end uint8
}

func (span indexBuildSpan) subspan(from, to uint8) indexBuildSpan
func (span indexBuildSpan) advance(done, total int) error
func (span indexBuildSpan) finish() error
```

Thread a span through the existing private builders, preserving their result types and all existing error behavior. A caller not observing progress passes `indexBuildSpan{}`. The direct calls in `internal/library/search_index_test.go` use a zero span.

```go
// internal/library/directory.go
func finalizeDirectoryIndex(ctx context.Context, index *directoryIndex, span indexBuildSpan) error

// internal/library/search_index.go
func buildSearchIndex(ctx context.Context, entries []Entry, span indexBuildSpan) (*searchIndex, error)
func buildTitleSearchIndex(ctx context.Context, entries []Entry, span indexBuildSpan) (*searchIndex, error)
func buildSearchDocuments(ctx context.Context, inputs []searchInput, fields func(int, func(string) error) error, span indexBuildSpan) (*searchIndex, error)

// internal/library/name_index.go
func buildNameIndexes(ctx context.Context, entries []Entry, span indexBuildSpan) (authors, series *nameIndex, err error)
func (index *nameIndex) finish(ctx context.Context, compare func(int, int) int, span indexBuildSpan) error
```

In `internal/library/inpx.go`:

```go
func openINPXCatalog(ctx context.Context, root, filename string) (*os.File, int64, error)
func inpxReadBudgets(ctx context.Context, root string, files []string) ([]float64, float64, error)
func readINPXCatalog(ctx context.Context, root, filename string, readBytes func(int)) ([]inpxEntry, int, error)
func readINPXReader(ctx context.Context, reader io.ReaderAt, size int64, readBytes func(int)) ([]inpxEntry, int, error)
func readINPXTable(ctx context.Context, table *zip.File, schema inpxSchema, volumePath string, readBytes func(int)) ([]inpxEntry, int, error)
func (directory *Directory) scanINPX(ctx context.Context, files []string, index *directoryIndex, report func(IndexProgress)) error

type inpxProgressReader struct {
    io.Reader
    readBytes func(int)
}

func (reader inpxProgressReader) Read(p []byte) (int, error)
```

`inpxReadBudgets` returns the declared uncompressed table sizes per archive in input order and their sum. Size arithmetic uses `float64` to avoid overflowing ZIP64 totals. A `nil` byte callback does not allocate or wrap the reader. `readINPX` retains its existing signature and uses nil. Tests belong in `internal/library/inpx_progress_test.go`.

In package `ader/internal/tui`, file `internal/tui/library_screen.go`, add `progress atomic.Uint32` and `sweep uint64` to `libraryLoading` and use the following signatures:

```go
func (s *libraryScreen) startIndex(reindex func(context.Context, func(library.IndexProgress)) error, enqueue func(func()))
func drawLibraryResults(view *gocui.View, s *libraryScreen, accent gocui.Attribute)
func libraryLoadingLine(columns, frame int, sweep uint64, progress library.IndexProgress, accent gocui.Attribute) (text string, cells int)
func libraryIndexBuildingLabel(columns int, percent uint8) string
```

Use `sync/atomic` and keep the previous loading timer and spinner-frame interfaces. `libraryLoadingLine` receives a supported interior width of at least ten, a spinner frame in the existing range, and the theme focus foreground. Open the production screen with `directory.ReindexWithProgress`. The nil-GUI path still starts no background work. Migrate the existing test-only `startIndex` doubles and add targeted scenarios in `internal/tui/library_loading_progress_test.go`. The existing real-GUI open/reopen test continues to cover eager opening for an ordinary directory.

## 3. Execution logic and invariants

### Reading and index construction

1. `ReindexWithProgress` goes through the same shared refresh acquisition and snapshot publication as `Reindex`; `Reindex` uses no observer. Never report from other callers' in-flight work, or for a non-INPX filesystem scan. If the context is already canceled, do not report or perform I/O. Use the existing directory detection and archive eligibility rules. No archive payload or book volume is read during detection.
2. If at least one INPX is detected and an observer was supplied, report `{IndexReadingINPX, 0}`. Preflight each ZIP central directory using the existing secure relative file open, regular-file validation and zips' size metadata; sum `UncompressedSize64` only for regular eligible `.inp` members (not `extra.inp` or other members). Close each file before proceeding to the next; avoid holding all archives open. Do not inflate or parse payloads during preflight. Preflight failures other than context cancellation get zero weight; the normal import remains the sole authority on errors and partial-index warnings. Check the context before and during the preflight and after blocking operations; abort on cancellation. With no observer, skip preflight entirely.
3. Import normally in lexicographic archive and table order. Wrap eligible table readers with a byte counter only when an observer is present and the total is nonzero. Its `Read` calls the observer of bytes read with positive `n` and returns the underlying `n` and `err` unchanged. Count uncompressed data read, including ignored rows and line endings, not just accepted books. Cap contributions per archive at its preflight budget so that sizes changed between passes cannot break the scale. Increase the displayed percentage only on change using `min(99, int(100 * completedBytes / totalBytes))`; do not divide by zero. At each archive's finished or skipped outcome, mark any unused budget as processed. This does not change validation, deduplication, entry order or warning counts. No hundred-percent reading event until all import/deduplication work has finished with at least one readable archive. Propagate cancellation/expiry unchanged and do not treat it as a skipped archive.
4. After successful INPX import (including zero table bytes or zero books), report `{IndexReadingINPX, 100}` then `{IndexBuilding, 0}`, checking cancellation before reporting either and again after the building-start callback. On a fatal all-archives failure, emit neither event. The building stage starts before series width work and all search index construction.
5. For an observed INPX refresh with at least one accepted entry, initialize a tracker with last percentage zero and a root span from 0 through 100. Give the existing passes these ranges:

   | Pass | Span |
   | --- | --- |
   | Collect series stats | 0–5 |
   | Apply series widths | 5–10 |
   | Build full-text index | 10–45 |
   | Build title index | 45–75 |
   | Build author and series indexes | 75–99 |

   - Each entry pass counts entries visited, including entries without relevant metadata. For both book search indexes, preparing inputs takes the first 20% of its span; building the documents takes the remaining 80%.
   - Within author/series indexing, grouping by name takes the first 34% of its span, finishing the author index takes 34–67%, and finishing the series index takes 67–100%. Within each name index, sorting each group's book list and collecting inputs takes 0–40%, counting groups visited; building the documents takes 40–100%.
   - Within each document build, the initial input sort takes 0–10%, tokenizing inputs takes 10–50%, preparing and sorting the word order takes 50–60%, building the rune/bigram lookup takes 60–80%, and populating word-to-document lookups takes 80–100%. Count inputs visited (including those producing no tokens), unique words visited (including those skipped by the lookup rules), and documents visited, respectively. Sorting the input list and vocabulary is a milestone after completion, not a count of comparisons.
   - Map subspan bounds to the enclosing integer range with `start + floor((end-start)*bound/100)`. In loops, `advance(done, total)` reports at most once per 256 completed items and after the last item (sample when `done` is a positive multiple of 256 or equals `total`); map to `start + floor((end-start)*done/total)`, rounded down without risking an integer overflow. `finish()` marks its span end, including for empty passes and completed sorts. Only strictly increasing percentages below 100 are emitted. Never emit after observing cancellation, and propagate cancellation requested by an intermediate callback before doing further construction. Neither a disabled span nor a zero-length range does percentage arithmetic or calls the observer. Use existing data and loops, not extra passes or allocations per item.
   - An observed INPX with zero accepted entries uses the disabled span and has no intermediate building events. A non-INPX scan and all non-observed builds use the disabled span.
6. Set the completed snapshot and release the indexing slot under `directory.mu` as before. After unlocking and only if this refresh successfully published an INPX snapshot, report `{IndexBuilding, 100}` exactly once to its observer before returning success. At that point publication is committed; canceling from the final callback cannot retract it or turn success into an error. On error or cancellation observed before publication, retain the previous snapshot and warnings and do not report building 100. Never report with the lock held.

### Display and animation

7. Use the existing per-screen load identity, cancel context, one-shot frame timer, and completion callback. The worker's optional callback only updates the active load object's atomic mailbox; encode the stage in the high bits and percentage in the low eight bits. Rendering reads one coherent value. Do not enqueue UI events for progress; the existing ticks draw the latest value and advance both the four-frame spinner and a separate sweep counter by one. Cancellation and reopening detach the old mailbox. State and view mutations remain on the GUI thread. Don't enforce minimum display duration (including for 100%) or change editing, debouncing, resize closure, error or Escape behavior.
8. Render one line in the center of the results pane's interior, vertically and horizontally using visible terminal cell width and the current size. The spinner and single separating space always lead the text. Before INPX detection or for ordinary libraries use `Loading`. During INPX reading use `Reading INPX N%`; if this doesn't fit with the spinner, try `Read N%`, then `ReadN%`. During building use `Indexing N%`, then `Index N%`, then `Idx N%`, selecting the first variant that fits with the spinner and space. Show the entire percentage at every supported width, including 0% and 100% in a ten-column interior.
9. On each tick a two-cell accent sweeps over the label from left to right, not coloring the spinner or margin. For a label of `L` cells, `start = (sweep mod (L+1)) - 1`; accent the intersection of `[start, start+2)` and `[0,L)`. The label consists of one-cell characters. Use the selected theme's `FocusColor` as foreground for the accent, the normal footer foreground for the other cells, and leave the background unchanged. The style must not affect centering or leak into adjacent content. Keep the existing spinner sequence and timing. Once complete or errored, remove the loading line and animation as before.

## 4. Behavior scenarios

The existing tests for eager loading and closing remain in force. New dedicated QA tests:

| ID | Package | Given / When / Then |
| --- | --- | --- |
| TC-06 | library | Refresh a prior INPX snapshot from two archives with unequal table sizes, a large excluded `extra.inp`, and at least 1,024 accepted books with nonblank metadata. Reading starts at 0, emits the known byte-weighted archive boundary, rises strictly and reaches 100 before building 0. Building rises strictly, including a partial first pass (between 0 and 5) and intermediate values during search construction (between 10 and 45). At building 0 the prior snapshot is still searchable; at the sole building 100 the new count and search results are already visible. Canceling from that last callback still returns success. |
| TC-07 | library | Exercise empty but readable INPX, unreadable INPX mixed with a good archive, only unreadable INPX, and no INPX. Empty INPX reports exactly building 0 and 100; the mixed import reports intermediate building progress and 100. Errors and partial warnings stay as before; an all-invalid input never reports 100 or building; ordinary refresh has no events. |
| TC-08 | library | Cancel from an intermediate reading observer while refreshing a directory with a prior INPX snapshot, and cancel a separate attempt before calling. The old snapshot remains, no building or reading completion is reported, and errors match `context.Canceled`; the pre-canceled attempt emits no progress. |
| TC-09 | tui | Render ordinary, reading and indexing lines across spacious, resized and minimum interiors and apply loading ticks. Verify all indexing percentages fit at the minimum, all three label forms are selected at their width boundaries, and the spinner, centering and accent sweep remain correct. Exercise the indexing label and sweep in the existing Linux real-GUI PTY test at both terminal sizes. |
| TC-10 | tui | Report several reading and building percentages from the worker on an active screen, cancel/reopen and deliver a late intermediate or final building update from the old attempt. Rendering shows the latest coherent stage and percent without enqueuing progress callbacks; stale progress does not affect the new screen. |
| TC-11 | library | Refresh a directory with a prior INPX snapshot and changed catalog. In separate attempts cancel at building 0 and from a strictly intermediate building callback; both refreshes return `context.Canceled`, report no subsequent construction progress, and retain the prior count, warnings and searchable contents. |

Verify the library refresh against temporary INPX fixtures and the loading line in the real terminal test (normal and minimum PTY). The existing entry/reentry and loading lifecycle tests cover opening, dismissal and completion. Do not use the user's library.

## 5. Out of scope

Estimated time remaining, a combined reading/building percentage, a per-archive display, persisting progress, ordinary directory progress percentages, and changes to search or INPX import semantics.
