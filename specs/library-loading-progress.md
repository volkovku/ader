# INPX reading progress and animated loading highlight

## 1. Context and locked assumptions

Extend [Library loading](library-loading.md). While loading a registered INPX library, show the percentage of eligible INPX table data processed across matching archives, then show an indeterminate `Indexing…` stage while building the search snapshot. Both stages keep the spinner and add a theme-accent sweep. Opening an ordinary directory still shows `Loading`, with the same sweep. Percentages describe input bytes, not elapsed time, number of books, or the whole indexing operation. Keep existing input, cancellation, warning and error behavior.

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
    Percent uint8 // Only meaningful for IndexReadingINPX; zero for IndexBuilding.
}

func (directory *Directory) ReindexWithProgress(ctx context.Context, report func(IndexProgress)) error
func (directory *Directory) acquireIndex(ctx context.Context, refresh bool, report func(IndexProgress)) (*directoryIndex, error)
func (directory *Directory) scan(ctx context.Context, report func(IndexProgress)) (*directoryIndex, error)
```

Callbacks are optional and synchronous, owned by that refresh only. Invoke them without `directory.mu` held. They must return promptly and must not wait for the in-flight snapshot. The existing `Library` interface, `Directory.Reindex`, search, and status remain unchanged. Lazy operations pass nil to `acquireIndex`, including the caller in `internal/library/name_index.go`.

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
```

Use `sync/atomic` and keep the previous loading timer and spinner-frame interfaces. `libraryLoadingLine` receives a supported interior width of at least ten, a spinner frame in the existing range, and the theme focus foreground. Open the production screen with `directory.ReindexWithProgress`. The nil-GUI path still starts no background work. Migrate the existing test-only `startIndex` doubles and add targeted scenarios in `internal/tui/library_loading_progress_test.go`. The existing real-GUI open/reopen test continues to cover eager opening for an ordinary directory.

## 3. Execution logic and invariants

### Reading and index construction

1. `ReindexWithProgress` goes through the same shared refresh acquisition and snapshot publication as `Reindex`; `Reindex` uses no observer. Never report from other callers' in-flight work, or for a non-INPX filesystem scan. If the context is already canceled, do not report or perform I/O. Use the existing directory detection and archive eligibility rules. No archive payload or book volume is read during detection.
2. If at least one INPX is detected and an observer was supplied, report `{IndexReadingINPX, 0}`. Preflight each ZIP central directory using the existing secure relative file open, regular-file validation and zips' size metadata; sum `UncompressedSize64` only for regular eligible `.inp` members (not `extra.inp` or other members). Close each file before proceeding to the next; avoid holding all archives open. Do not inflate or parse payloads during preflight. Preflight failures other than context cancellation get zero weight; the normal import remains the sole authority on errors and partial-index warnings. Check the context before and during the preflight and after blocking operations; abort on cancellation. With no observer, skip preflight entirely.
3. Import normally in lexicographic archive and table order. Wrap eligible table readers with a byte counter only when an observer is present and the total is nonzero. Its `Read` calls the observer of bytes read with positive `n` and returns the underlying `n` and `err` unchanged. Count uncompressed data read, including ignored rows and line endings, not just accepted books. Cap contributions per archive at its preflight budget so that sizes changed between passes cannot break the scale. Increase the displayed percentage only on change using `min(99, int(100 * completedBytes / totalBytes))`; do not divide by zero. At each archive's finished or skipped outcome, mark any unused budget as processed. This does not change validation, deduplication, entry order or warning counts. No hundred-percent reading event until all import/deduplication work has finished with at least one readable archive. Propagate cancellation/expiry unchanged and do not treat it as a skipped archive.
4. After successful INPX import (including zero tables bytes or zero books), report `{IndexReadingINPX, 100}` then `{IndexBuilding, 0}`, checking cancellation before emitting either. On a fatal all-archives failure, do not emit completion or building events. The building event precedes series width work and all search index construction; the snapshot still publishes atomically after finalization. On a failed or canceled refresh retain the previous snapshot and warnings. An observer may request cancellation from its callback; don't begin a new phase once canceled.

### Display and animation

5. Use the existing per-screen load identity, cancel context, one-shot frame timer, and completion callback. The worker's optional callback only updates the active load object's atomic mailbox; encode the stage in the high bits and percentage in the low eight bits. Rendering reads one coherent value. Do not enqueue UI events for progress; the existing ticks draw the latest value and advance both the four-frame spinner and a separate sweep counter by one. Cancellation and reopening detach the old mailbox. State and view mutations remain on the GUI thread. Don't enforce minimum display duration or change editing, debouncing, resize closure, error or Escape behavior.
6. Render one line in the center of the results pane's interior, vertically and horizontally using visible terminal cell width and the current size. The spinner and single separating space always lead the text. Before INPX detection or for ordinary libraries use `Loading`. During INPX reading use `Reading INPX N%`; if this doesn't fit with the spinner, try `Read N%`, then `ReadN%`. During building use `Indexing…`, falling back to `Index…` if needed. All variants fit the minimum; don't truncate the percent or omit the ellipsis. Use the Unicode ellipsis `…` (U+2026). No percentage appears in the building stage.
7. On each tick a two-cell accent sweeps over the label from left to right, not coloring the spinner or margin. For a label of `L` cells, `start = (sweep mod (L+1)) - 1`; accent the intersection of `[start, start+2)` and `[0,L)`. The label consists of one-cell characters; apply styling without breaking UTF-8. Use the selected theme's `FocusColor` as foreground for the accent, the normal footer foreground for the other cells, and leave the background unchanged. The style must not affect centering or leak into adjacent content. Keep the existing spinner sequence and timing. Once complete or errored, remove the loading line and animation as before.

## 4. Behavior scenarios

The existing tests for eager loading and closing remain in force. New dedicated QA tests:

| ID | Package | Given / When / Then |
| --- | --- | --- |
| TC-06 | library | Two INPX files with asymmetric table bytes and a large excluded `extra.inp`. Observe an index refresh. Reading starts at zero, emits intermediate byte-weighted percentages (including a known archive boundary, not a file-count percentage), increases monotonically, reaches 100 only on read completion, and then reports building before the new snapshot is visible. The final snapshot has the expected catalog books. |
| TC-07 | library | Exercise empty but readable INPX, unreadable INPX mixed with a good archive, only unreadable INPX, and no INPX. Good/empty imports reach the building phase; errors and partial warnings stay as before; an all-invalid input never reports 100 or building; ordinary refresh has no events. |
| TC-08 | library | Cancel from an intermediate reading observer while refreshing a directory with a prior INPX snapshot, and cancel a separate attempt before calling. The old snapshot remains, no building or reading completion is reported, and errors match `context.Canceled`; the pre-canceled attempt emits no progress. |
| TC-09 | tui | Render ordinary, reading and indexing lines across spacious, resized and minimum interiors; apply loading ticks. The labels, spinner, percent, ellipsis, and two-axis centering match rules 6–7; the focused cells move with the sweep and do not alter width or bleed. |
| TC-10 | tui | Report several reading percentages then building from the worker on an active screen, cancel/reopen and deliver a late update from the old attempt. Rendering shows the latest coherent stage without enqueuing progress callbacks; stale progress does not affect the new screen. |

Verify the production UI in a real terminal with a temporary INPX fixture: observe intermediate percentage plus color movement, switch to `Indexing…` without percent, confirm geometry at two sizes and disappearance after success or Escape. Do not use the user's library.

## 5. Out of scope

Estimated time remaining, indexing percentages, a per-archive display, persisting progress, ordinary directory progress percentages, and changes to search or INPX import semantics.
