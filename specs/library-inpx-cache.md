# Session cache for INPX library indexes

## 1. Context and locked assumptions

Keep the last successfully built index of each opened INPX library in memory until the reader exits. On each TUI entry, compare the direct INPX filenames and content hashes before deciding whether to reuse the snapshot. This supersedes the unconditional rebuild on entry in [Library loading](library-loading.md). [INPX selection and import](library-inpx.md), [loading and progress](library-loading-progress.md), and explicit directory refresh retain their existing behavior except where specified below.

## 2. Go package layout, data contracts and interfaces

Module `ader`. In package `ader/internal/library`, update `internal/library/directory.go`:

```go
type directoryIndexMode uint8

const (
    directoryIndexLazy directoryIndexMode = iota
    directoryIndexRefresh
    directoryIndexUseINPXCache
)

// Add to directoryIndex:
// inpxHashes map[string]inpxDigest

func (directory *Directory) PrepareWithProgress(ctx context.Context, report func(IndexProgress)) error
func (directory *Directory) acquireIndex(ctx context.Context, mode directoryIndexMode, report func(IndexProgress)) (*directoryIndex, error)
func (directory *Directory) scan(ctx context.Context, cached *directoryIndex, report func(IndexProgress)) (*directoryIndex, error)
```

`scan` may return the supplied non-nil `cached` pointer on reuse; a successful scan that builds an index returns a new pointer. The immutable `inpxHashes` is keyed by exact direct filename; `nil` means there is no complete fingerprint. `PrepareWithProgress` is a concrete method for application entry; do not extend the `Library` interface. Keep `NewDirectory`, `Reindex`, `ReindexWithProgress`, `IndexStatus` and `IndexProgress` unchanged. Migrate the lazy caller in `internal/library/name_index.go` to `directoryIndexLazy` along with the callers in `directory.go`. The two existing test callers of `acquireIndex` in `book_order_test.go` and `word_search_test.go` require the same mechanical migration.

In `internal/library/inpx.go`:

```go
type inpxDigest [sha256.Size]byte // crypto/sha256

func hashINPXCatalog(ctx context.Context, file *os.File, size int64, buffer []byte) (inpxDigest, error)
func (directory *Directory) matchesINPX(ctx context.Context, files []string, hashes map[string]inpxDigest, buffer []byte) (bool, error)
func readINPXCatalog(ctx context.Context, root, filename string, readBytes func(int), buffer []byte) (entries []inpxEntry, skipped int, digest inpxDigest, hashed bool, err error)
func (directory *Directory) scanINPX(ctx context.Context, files []string, index *directoryIndex, report func(IndexProgress), buffer []byte) error
```

In package `ader/internal/tui`, add `libraryDirectories map[string]*library.Directory` to `reader` in `internal/tui/tui.go`. Update `openLibraryScreen` and `closeLibraryScreen` in `internal/tui/library_screen.go` without changing signatures. `libraryScreenSource`, `startIndex`, existing errors, and keybindings are unchanged. The cache is owned by the GUI thread; no worker accesses the map.

**Stages:** Contract adds declarations and `panic("not implemented")` stubs for new or behavior-changing bodies, and mechanically migrates existing production calls for compilation. QA adds the TC tests in `internal/library/inpx_cache_test.go` and a Linux PTY scenario in `internal/tui/library_loading_realgui_linux_test.go`, and mechanically migrates the two private-helper test callers. Dev implements in `internal/library/{directory,inpx}.go` and `internal/tui/library_screen.go`; `name_index.go` and `tui.go` need only contract-stage changes.

## 3. Execution rules and invariants

### Directory snapshots

1. `PrepareWithProgress` uses `directoryIndexUseINPXCache`. `Reindex` and `ReindexWithProgress` always rebuild (`directoryIndexRefresh`); nonblank search, grouping and open retain current lazy acquisition (`directoryIndexLazy`). Use the existing mutex and in-flight slot. Pre-canceled operations perform no I/O. Lazy callers can read the prior snapshot during preparation or refresh. A caller waiting for the slot can cancel independently; a prepare evaluates the latest snapshot after obtaining the slot, not one captured while waiting.
2. In conditional mode pass the current snapshot to `scan` as the reuse candidate. In other modes pass nil. First validate and list the root with the usual errors and context precedence. Discover only direct regular `.inpx` files, case-insensitive extension, sorted by exact filename as today. Ignore links, directories, nested files, and book/volume changes for validation. No INPX files means the ordinary scan, even if the previous snapshot was INPX. Ordinary snapshots never qualify for reuse.
3. For nonempty INPX input, reuse only if the previous snapshot has a complete fingerprint and the exact set of names and every digest match. Check count and all names before reading bytes. Compare raw whole-file SHA-256 digests, not mtimes, lengths, ZIP metadata, or extracted rows. Use the existing `openINPXCatalog` (secure relative open, regular file check) and close each file before proceeding. Stream the opened file's byte extent through a reusable bounded buffer, check context during reads and after I/O, and reject a short read. Do not retain open files or full catalog bytes. Stop comparison at the first mismatch or ordinary I/O error; an I/O error cannot prove a match and falls through to a normal import attempt. Context cancellation or deadline aborts instead. A match returns the same snapshot with identical `Status`, warnings and `IndexedAt`, with no ZIP parsing, index build, or progress callbacks.
4. On an INPX build (lazy, forced or cache miss), retain the existing optional progress preflight, then open each catalog for import. Hash the bytes from the same regular file handle and byte extent passed to the ZIP parser, with one bounded scratch buffer reused across the scan. Use the existing cancellation checks and close handling. A non-context open or hash/read error is an unreadable archive for the existing warning/all-files-failed logic; do not record a digest for it. If raw bytes were hashed successfully, record the digest even if ZIP/schema/table validation later fails; an unchanged fully hashed malformed companion can reproduce the same warning without rebuilding. If any discovered name could not be hashed fully but at least one archive was imported, publish the partial INPX index with its normal warnings and a nil fingerprint; try again on the next entry. Keep ordering, deduplication, skipped counts, lazy book volumes, and archive error identities unchanged. A successful empty INPX archive still has a cacheable snapshot. There is no filesystem-wide atomic read of catalogs edited concurrently; the next entry always revalidates the files.
5. Publish entries, search structures, hashes and status together under `directory.mu` only on a successful new build. Stamp a new `IndexedAt` and emit the existing final INPX building 100 event only if that operation published a new INPX snapshot (callback after unlocking). Cache hits neither publish nor emit a completion progress percentage. Cancellation observed before publication or an error leaves the previous snapshot and its fingerprint untouched and releases the slot. Keep the existing behavior for cancellation from a final progress callback after publication.

### Reader and TUI

6. The cache is per `reader`, keyed by the exact registered path (already absolute and cleaned by the registry), not the display name or list position. `openLibraryScreen` uses the remembered directory for that path if present and otherwise constructs one normally. Keep validation, terminal minimums, query/order reset and fresh screen identity. On a real GUI use `PrepareWithProgress` as the existing asynchronous `startIndex` operation. The nil-GUI navigation path still starts no background work. While checking hashes show the existing plain `Loading` line; on a hit clear it via normal completion with no `Reading INPX` or `Indexing` phase. On a rebuild keep existing progress, debouncing, resize and warning behavior. Preserve the existing failure rendering and search suppression: a failed preparation is an error on that screen, not permission to search the old snapshot. Closing and reentering starts another preparation.
7. On close (including Escape, successful book open, or resize), cancel the screen's search and index work as today. Before dropping the screen, retain its concrete directory under the registered path if the last published status is INPX. Allocate the map only on first retention. A successful fallback to ordinary filesystem mode removes the previous cache entry at close; an ordinary or unindexed directory is not retained. If a replacement attempt failed or was canceled and the prior snapshot is INPX, retain it. These rules also apply when the backend committed before a GUI completion could be applied. Do not modify the slot or snapshot from the GUI; read `Status()` under the directory's existing lock. Generic test doubles are not cached. Closing one library cannot drop another library's index. Keep the existing draw-failure teardown and stale callback guards.

## 4. Behavior scenarios

Each row maps to one Go test function; use subtests for variants. Use temporary catalogs and the existing archive/PTY helpers. Assert on observable results, warnings, progress and `Status`, without sleeps for filesystem timestamps or direct assertions on private cache keys.

| ID | Package | Given / When / Then |
| --- | --- | --- |
| TC-01 | library | A lazily indexed valid catalog, and separately an empty but readable catalog built by an initial prepare. Prepare unchanged after changing only catalog mtime and adding a normal book/volume or nested `.inpx`. Status (including timestamp) and search results stay the same; the observer sees no events. |
| TC-02 | library | A prepared catalog is replaced by a valid catalog with different metadata but the same filename, raw size and restored mtime (use stored ZIP members). Prepare again: old title disappears, new title appears, and ordinary INPX reading/building events occur, ending in building 100. |
| TC-03 | library | Prepare a catalog and successively add another direct regular `.INPX`, rename it without changing content, remove it, then remove the last catalog. Add and remove change results/counts as appropriate, rename rebuilds despite identical bytes, and removing all catalogs selects the filesystem index. A change to a normal book between two prepares in filesystem mode is visible. |
| TC-04 | library | A valid catalog with a byte-readable but invalid companion is indexed with one skipped-file warning. Prepare unchanged, then fix the companion: warning and status survive the hit with no progress; the fix triggers a build and clears the warning. Separately, remove a companion on the first reading-0 callback after discovery and restore it with identical bytes before the next prepare: the partial index cannot claim a hit and the restored catalog is imported. |
| TC-05 | library | Start with a good INPX index. Replace the only archive with invalid bytes and prepare: return `ErrInvalidINPX` and preserve old status and search results. Restore the exact original bytes and prepare: hit without reporting progress. A missing root during prepare also returns its normal error rather than serving stale data. |
| TC-06 | library | A good index is followed by a changed catalog. An already canceled prepare emits nothing; cancel a second prepare from building 0 and check `context.Canceled`, unchanged status/results and no building 100. A subsequent uncanceled prepare publishes the changed index. |
| TC-07 | library | After a cacheable successful scan, explicitly call `ReindexWithProgress` with unchanged catalogs; both INPX stages run and building 100 is observed. A subsequent `PrepareWithProgress` emits no progress. |
| TC-08 | tui (Linux PTY) | Open and close two temporary registered INPX libraries using actual screens, then reenter each unchanged: both statuses are retained, the screen still starts with empty query/default order, and completion removes loading. Break one catalog and reenter: an error appears in the results pane and a typed query does not search the retained snapshot. Restore the exact original bytes and reenter: the error clears, the old index timestamp is retained, and search works. |

## 5. Out of scope

Disk persistence, limits or eviction for INPX libraries during a reader session, foreground validation, a hash-specific progress UI, filesystem watches, content-file fingerprinting, manual refresh UI, and changes to search or INPX format rules.
