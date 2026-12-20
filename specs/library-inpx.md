# INPX directory libraries

## 1. Context and locked assumptions

Register and open a library as before. On the first nonblank search, select INPX exclusively if the registered root contains any regular `.inpx` file. Otherwise keep the existing recursive file library. INPX is a ZIP of UTF-8 catalog tables, not a book format. The selected root is also the root for local books and ZIP volumes. Metadata is indexed without touching any book data; failure to load an individual book is reported only when opening it.

[7z volumes in INPX libraries](library-inpx-7z.md) extends the ZIP baseline below with explicit 7z volumes and a fallback for repacked collections.

## 2. Go contracts and stage files

Module `ader`. In `internal/book/book.go` add the comparable value type:

```go
// Location identifies either a file or one exact member of a ZIP file.
type Location struct {
    Path   string // Filesystem path; absolute when returned by a library or history.
    Member string // Slash-separated ZIP member; empty for a standalone file.
}
```

In `internal/bookfile/open.go`, add these functions and sentinels. Keep `Format`, `Open`, and `ReadMetadata` behavior for ordinary input unchanged.

```go
var ErrInvalidLocation = errors.New("invalid book location")
var ErrArchiveMemberNotFound = errors.New("book archive member not found")
var ErrArchiveMemberAmbiguous = errors.New("ambiguous book archive member")

func ValidArchiveMember(name string) bool
func OpenLocation(ctx context.Context, location book.Location) (*book.Book, error)
```

In `internal/fb2/open.go` add `func OpenReader(in io.Reader) (*book.Book, error)`. In `internal/epub/open.go` add `func OpenReader(in io.ReaderAt, size int64) (*book.Book, error)`. Reuse the existing decoders. In EPUB, share an internal `func newPublication(files []*zip.File) (*publication, error)` between standalone and embedded archives. Keep the existing standalone EPUB metadata reader and its file ownership.

In `internal/library/contracts.go`, extend `IndexStatus` without removing the existing fields; add the error and the filename accessor. Keep `Library`, `Directory`, `SourceID`, `EntryID`, and `Entry` layouts otherwise unchanged.

```go
type IndexStatus struct {
    Indexed         bool
    BookCount       int
    IndexedAt       time.Time
    INPX            bool
    SkippedINPXFiles int
    SkippedINPXRows  int
}

var ErrInvalidINPX = errors.New("invalid INPX catalog")

func (entry Entry) Filename() string
```

Define `Entry.Filename` in `internal/library/inpx.go` with the following private contracts. Paths in `inpxEntry.location` are root-relative and slash-separated. The `files` passed to `scanINPX` are the sorted base names found in the selected root, not absolute paths. `readINPX` returns entries local to one INPX archive and a skipped-record count; never returns entries or skipped-record counts on a fatal archive error. `scanINPX` adds entries and warnings to the unsent snapshot (the caller discards the snapshot on error). `openINPX` opens an already validated snapshot location; it does not read the catalog.

```go
type inpxEntry struct {
    location book.Location
    metadata book.Metadata
}

func readINPX(ctx context.Context, filename string) ([]inpxEntry, int, error)
func (directory *Directory) scanINPX(ctx context.Context, files []string, index *directoryIndex) error
func (directory *Directory) openINPX(ctx context.Context, location book.Location) (*book.Book, error)
```

In `internal/library/directory.go` replace `OpenWithPath` with `func (directory *Directory) OpenWithLocation(ctx context.Context, id EntryID) (*book.Book, book.Location, error)`. Keep `directoryIndex` and `directoryBookReader` layouts as they are; encode INPX keys as specified below. `Open` delegates to this operation. Existing directory opens still use `directoryBookReader.Open`.

Put the platform implementations of `func openINPXRelative(ctx context.Context, root, name string) (*os.File, error)` in `internal/library/inpx_open_unix.go` and `internal/library/inpx_open_windows.go`. They open a verified relative path without following symlinks below the root; the caller checks the returned handle is regular and decodes from it. Use the `golang.org/x/sys` version already pinned by `golang.org/x/net` for no-follow handle-relative opens, keeping Go 1.21 and the repository's existing Unix and Windows targets. Both platform files are Dev implementation files.

In `internal/history/history.go`, add `Member string` to `RecentBook`, `BookMember string` to `Startup`, and `Member string` with JSON tag `json:"member,omitempty"` to `event`. Keep their other fields and tags unchanged. Use these signatures:

```go
func OpenBook(location book.Location, author, title string) (*Session, Position, error)
func openBook(filename string, location book.Location, author, title string) (*Session, Position, error)
func replay(file *os.File, location book.Location) (string, Position, error)
```

In `internal/history/compact.go` change only the key for distinct openings; import `ader/internal/book` to use `book.Location`. In `internal/tui/library_screen.go` replace the screen port's `OpenWithPath` with `OpenWithLocation(ctx context.Context, id library.EntryID) (*book.Book, book.Location, error)` and add `Status() library.IndexStatus` to the port. Add `status library.IndexStatus` to `librarySearchResult` and declare `func libraryResultsTitle(s *libraryScreen, cells int) string`, where `cells` is the available title width excluding the border corners. In `internal/tui/tui.go` use `func (r *reader) loadBook(location book.Location) error` and `func (r *reader) useBook(location book.Location, b *book.Book) error`; `Run` keeps its signature. Update `internal/tui/open.go` to construct a location from the selected file or recent. These are cutovers, not compatibility wrappers.

**Contract stage:** add the declarations and `panic("not implemented")` stubs, plus signature-only migrations of production call sites necessary for `go build`. Existing methods which need changes beyond a mechanical wiring change can themselves become temporary stubs; do not implement new behavior. Do not edit tests. **Dev stage implementation files:** `internal/{bookfile,fb2,epub}/open.go`, `internal/library/{directory,inpx}.go`, `internal/history/{history,compact}.go`, `internal/tui/{tui,open,library_screen}.go`. Keep approved signatures and public layouts.

**QA files:** new tests in `internal/library/inpx_test.go`, `internal/history/inpx_test.go`, `internal/tui/inpx_test.go`; mechanically update existing tests calling the replaced methods/signatures (including the screen stub and title-search, history and compaction tests). Keep their original behavioral coverage. ZIP fixtures are built with the standard library, not fetched or extracted from a third-party checkout. Configure temporary state paths for UI journal tests, as in existing TUI tests. Use manual screen source doubles only in tests.

## 3. Execution rules and invariants

### Selection, snapshots and identity

1. Keep registration (including JSON, available tabs and labels) unchanged. `NewDirectory` and blank queries do no source I/O. For each scan, validate the root as before and read its direct entries in lexicographic name order. Select regular files with case-insensitive `.inpx` extension; do not follow a symlink to one or descend looking for INPX. If no such file exists, perform the ordinary recursive filesystem scan exactly as before. If any exists, do not visit any books, ZIP volumes, or subdirectories while scanning the catalog. A root read error aborts the scan.
2. Import all selected INPX files in that order. On a non-context fatal archive error, discard everything read from that INPX, increment `SkippedINPXFiles`, retain its filename and error as a possible diagnostic, and continue. If none are readable, return an error matching `ErrInvalidINPX` with the failed filenames and underlying errors, not an empty or filesystem snapshot. If at least one is readable, publish entries from readable archives only (even if none remain), with `INPX: true`, archive failure count, and sum of malformed rows from readable archives. Deleted or unsupported records and repeated locations are intentional omissions, not warnings.
3. For each entry with no member, the opaque key is the slash-separated relative file path as before. With a member the key is `path + "\x00" + member`. NUL never occurs in a valid path or member. Deduplicate by this key across all readable INPX files; the first usable row wins. Distinct members in one ZIP are distinct books. INPX file names, row offsets and `LIBID` do not affect identity. `Entry.Filename` returns the last slash-separated path component of the member if present, else of the file key; preserve the ordinary filesystem filename fallback. Source ID remains `directory:<absolute path>`.
4. Populate the same search indexes and series widths, in both modes. Keep once-per-snapshot publication and existing search ranking, case/whitespace handling, grouping, result ownership, sorting, cancellation and blank query rules. Check context at scan start, between INPX files and members, on each table row, after blocking I/O, and before publication. Cancellation is not a warning and wins over an I/O/parse failure if already observed. Failed or canceled refreshes leave the previous snapshot, count, warnings and timestamp intact. Refresh redetects INPX; removing all direct INPX files and successfully refreshing returns to filesystem mode.

### INPX format

5. Open INPX using `archive/zip`. An optional regular root ZIP member `structure.info` (case-insensitive) supplies semicolon-separated column names, with ASCII case ignored, surrounding whitespace and one trailing semicolon allowed. All column names must be nonempty and unique after normalization; `FILE` and `EXT` are required. Ignore unknown columns without shifting offsets. More than one root `structure.info`, an invalid or unreadable schema, or schema size over 64 KiB is a fatal error for that archive. Decode as UTF-8, accepting an initial UTF-8 BOM. When the schema is absent, use MyHomeLib's default:

   ```text
   AUTHOR;GENRE;TITLE;SERIES;SERNO;FILE;SIZE;LIBID;DEL;EXT;DATE;LANG;LIBRATE;KEYWORDS
   ```

6. Read all regular `.inp` ZIP members (case-insensitive), except `extra.inp` (case-insensitive base name, online-only). Process in lexicographic member-name order and physical line order. Duplicate eligible member names or no eligible tables make the archive invalid. Stream tables directly; support LF, CRLF, and final rows without a newline, and skip an initial UTF-8 BOM in each table. Read and verify entries through EOF. An unreadable table, decompression or checksum error, or line exceeding a 1 MiB scanner buffer is a fatal error for that archive. An empty table is readable and contributes no books. Close ZIP files and readers on all paths.
7. Ignore blank lines. Split rows on byte `0x04`, retaining empty interior fields. One optional extra empty terminal field is allowed. Missing trailing optional fields read as empty, but a row must reach the `FILE` and `EXT` columns. Invalid UTF-8, NUL, a nonempty overflow field or more than one overflow field, invalid `DEL`, empty locator fields, and unusable locator syntax are malformed rows (one warning each). Empty or zero `DEL` means live, a positive unsigned decimal value means deleted (omit before interpreting its locator). Any nonempty non-ASCII-digit `DEL` is invalid. All nonempty strings of decimal digits are valid flags, including leading zeroes, regardless of length. Extensions other than `fb2` and `epub` are unsupported and omitted, not malformed. Extension matching is case-insensitive, accepts an optional single leading dot, and does not change the spelling used for lookup.
8. Trim Unicode outer whitespace in consumed fields. Split `AUTHOR` on `:`, then each author on at most the first two commas (`last,first,middle`). Trim each component, drop empty components and join the rest with one space in last/first/middle order. Keep author order and case; omit blank authors. Use `TITLE` and `SERIES` as metadata; preserve a blank title for title search. Use `book.ParseSeriesNumber(SERNO, false)` for nonblank values other than plain `0`; zero, absent and unparseable numbers remain unnumbered. Do not parse unrelated metadata, scripts or user-supplied settings from the archive.
9. Normalize `FILE` and `FOLDER` backslashes to slashes. Reject an absolute path, drive/volume syntax (including any colon), control characters, NUL or a `..` component before cleaning. These paths must also be local and representable on the host. A `FILE` ending with a slash or cleaning to `.` is invalid; `FOLDER` may be empty or clean to `.`. Collapse redundant separators and `.` components with slash-based cleaning. Form the file/member name by appending `.` and the extension to clean `FILE` unless it already ends in that extension, comparing case-insensitively. If schema lacks `FOLDER`, use the `.inp` member's normalized relative path with its extension replaced by `.zip` for the volume. If schema supplies `FOLDER`, a non-directory-form path ending in `.zip` (case-insensitive) denotes a volume; a `FOLDER` ending in `/` or any other nonempty `FOLDER` denotes a directory, and an empty `FOLDER` denotes the root. When a volume is used, do not prepend `FOLDER` to the member name. Ignore `INSNO`; matching a different member by its position after a ZIP changes can open the wrong book. `ValidArchiveMember` accepts only safe, nonempty, already-clean slash-relative paths, with no backslashes, colon, `.`/`..` components, or control characters, regardless of the host. Preserve ZIP member spelling for matching.

[INPX ratings in library book results](library-result-rating.md) adds `LIBRATE` as optional display metadata for accepted rows.

### Opening and journal

10. `OpenWithLocation` preserves the old context/source/key/membership precedence. On success with an ordinary snapshot, return its existing book and the absolute file path in `book.Location`. For INPX, split the known key, convert the file part to a host path under the registered root, and open the standalone book or exact member. Reject symlinks inside the root for INPX content paths (including ancestor components); the registered root itself may be a symlink. Verify intermediates are directories and the final path is a regular file. Preserve filesystem errors. Check context before opening and after the opener returns; on failure return nil book and zero location as before, wrapping the entry error with context about its location. No member is ever extracted to disk.
11. `OpenLocation` checks context before I/O and after opening/decoding. Empty `Member` delegates to existing `bookfile.Open`. Otherwise validate `Member` and require a case-insensitive `.zip` container and an FB2 or EPUB member extension, returning `ErrInvalidLocation` for a malformed location. Select the uniquely matching exact regular member name; duplicates match `ErrArchiveMemberAmbiguous`. Missing member errors match both `ErrArchiveMemberNotFound` and `os.ErrNotExist`. A missing volume also preserves `os.ErrNotExist`; opening corrupt books or archives preserves their underlying errors. FB2 decodes from the member reader. EPUB buffers only the selected member for random access, then uses the shared EPUB decoder. Close zip handles and selected member readers on every path. Ordinary CLI, file browser and single-FB2 ZIP dispatch do not acquire special multi-book handling.
12. Journal `book_opened` persists the absolute volume/file path and the optional exact `member`. Use the pair as the lookup and deduplication key in replay, recents and compaction. Preserve prior IDs for standalone books and prior events with no member; for new members, generate the ID by the existing journal ID algorithm applied to `absolutePath + "\x00" + member`. Old journal records are readable without migration. Opening from a library uses the returned location; recents and startup use the saved location directly, independent of registry and INPX changes. Missing archive or member at automatic startup follows the existing missing-book behavior (empty reader); for an explicit recent selection it shows an error in the dialog and keeps the current book. The reader's physical path remains the file or volume path (including for the File System tab's initial directory); title fallback for member books/recents is the member basename. Existing reading position, book decoding and failure handling otherwise remain unchanged.

### Search UI

13. Keep four modes, debounce, colors, navigation, focus and keybindings unchanged. Capture `source.Status()` with each completed successful async search or group lookup and carry it in the queued result, using existing stale-request guards. If there are skipped INPX files or rows, make the results title start with `[!] ` and append ` INPX: N files, M rows skipped` to the existing results title. This marks partial results even when there are no matches or only part of the title fits. The indicator is not a selectable row or an error; book opening, author/series groups and movement continue to work. Group exit restores the original result and its warning. A fatal catalog failure uses the existing search error path and no results. A missing book or member uses the existing open error path and leaves the selection and current book unchanged.

## 4. Behavior scenarios

Each row maps to one Go test; related variants may be subtests. Also exercise the actual terminal after implementation: register a mixed-content directory, search the INPX metadata, observe a partial-results warning, open two books from the same ZIP, then use Recents and automatic resume.

| ID | Package | Given / When / Then |
| --- | --- | --- |
| TC-01 | library | A root with a regular uppercase `.INPX`, a supported ordinary book, and INPX records for absent volumes. Construct, blank-search and then nonblank-search. Initial status stays zero; only INPX metadata appears even though no indexed books exist on disk, with `INPX` and matching count. |
| TC-02 | library | An actual book in a nested directory, a nested `.inpx`, a root symlink to INPX and a directory named `.inpx`. Search returns the ordinary book only with its original key and non-INPX status. |
| TC-03 | library | An INPX with no schema and multiple tables (uppercase extension, UTF-8 BOM, CRLF and no final newline), plus ignored metadata and `extra.inp`. Search titles, authors and series; verify author order, series number, blank metadata handling, inferred ZIP volume path, and opening the expected Cyrillic catalog record from its volume. |
| TC-04 | library | Two valid catalogs with differently ordered columns, an ignored column, Windows separators, `FOLDER` variants, and records duplicated by location but not by `LIBID`. Verify first readable record by archive/table/line order wins, distinct same-`LIBID` locations survive, trailing omissions, valid deleted flags and unsupported formats are skipped without warnings, and standalone FB2/EPUB and exact archived entries open. |
| TC-05 | library | A readable `.inpx` mixing valid and malformed rows (short table row, invalid UTF-8, invalid delete flag, missing locator, absolute/parent/drive path), a broken ZIP, and a catalog with an invalid schema, no eligible table, or corrupt later table. Search returns usable metadata and precise skipped-file/row counts; no partial entries from the failed archive, no filesystem fallback. |
| TC-06 | library | All direct INPX files invalid alongside a valid standalone book. Search fails with `ErrInvalidINPX`, lists failing filenames, leaves zero status, and never shows the ordinary book. Repair one archive to contain an empty `.inp` and retry: successful empty INPX snapshot, still no filesystem fallback. |
| TC-07 | library | Index normal books, introduce INPX then refresh, replace it with an invalid INPX and refresh, cancel a refresh, then remove it and refresh. Published contents and status switch only after successes; failed/canceled refresh leaves the previous snapshot unchanged. |
| TC-08 | library | A ZIP with two FB2 members and an embedded EPUB, records for nonexistent and duplicate member names, a missing volume, and a symlinked content path. Verify selected content (not catalog title or another member), distinct locations and stable IDs when `LIBID` changes, no extracted files, error identities for missing/ambiguous entries, and rejection of the symlink. |
| TC-09 | history | Two members with the same physical ZIP path and a legacy standalone journal event. Save different progress, reopen each, compact, and reload recents and startup. Positions, percentages, legacy ID, newest-first order and last member survive independently with the original absolute paths. |
| TC-10 | tui | A real temporary INPX library with a broken companion and a ZIP with two distinguishable books. Search through the screen source, inspect the warning title for completed results (including no matches) and keep books selectable. Open the two results, then reopen the first from Recents and the last saved location from startup state. Verify selected titles and per-member progress, and that choosing an indexed missing member leaves the selection/current book in place with an error. |
| TC-11 | library | An INPX with a duplicate/invalid schema, or duplicate table name, and a separate valid catalog. A refresh with only the invalid archive is fatal; with the valid catalog present it counts one failed file and imports only that valid catalog. |

## 5. Out of scope

Online collections, downloads, `collection.info` scripts or display names, separately configurable archive paths, RAR, TXT, FBD descriptors, index watching or persistence, eager indexing at registration, new command-line flags, and new keybindings.
