# 7z volumes in INPX libraries

## 1. Context and locked assumptions

Extend [INPX directory libraries](library-inpx.md) to read 7z book volumes. The Flibusta catalog `fb2.flibusta.lib.rus.ec.7z.inpx` has a `structure.info` without `FOLDER`. Its table `f.fb2-185838-188548.inp` lists `FILE=186056` and `EXT=fb2`. The collection contains `f.fb2-185838-188548.7z` with the exact member `186056.fb2`, stored with PPMd, not the previously inferred `.zip`. INPX discovery, metadata, registry, and search behavior stay unchanged. No external executable is required at runtime.

## 2. Go contracts and stage files

Module `ader`, Go 1.21. Keep the compatible `github.com/bodgit/sevenzip` v1.6.1 baseline in `third_party/sevenzip`, including its license. Use `github.com/stangelandcl/ppmd` v0.1.1 for the PPMd codec absent from that sevenzip release. Use the existing Zstandard dependency. Dependencies are declared and cached before the isolated implementation stage. Do not use a path-based archive reader to reopen an already verified file.

The local sevenzip adaptation enables one-member reading through `func NewReaderUncached(r io.ReaderAt, size int64) (*Reader, error)` without pooling a solid decoder after the selected member closes. Keep the upstream cached reader API for other callers. Expose `CRC32Defined bool` alongside the existing `FileHeader.CRC32` field. Take directory mode from the format's empty-stream/non-file flags as well as file mode metadata. Add no new Ader-facing public API.

In `internal/book/book.go`, update the existing `book.Location` comments to describe the path of a standalone file or archive and the exact slash-separated ZIP/7z member. Do not change the type layout, journal JSON, or book position API. Preserve all existing exported method and function signatures, including `bookfile.OpenLocation`, `bookfile.OpenLocationFile`, and `(*library.Directory).OpenWithLocation`.

In `internal/library/directory.go`, change the private `directoryIndex.keys` type to `map[string]bool`: membership still determines which keys can open; a true value allows the inferred-volume fallback. Change the private `inpxEntry` type in `internal/library/inpx.go` and the private open signature as follows:

```go
type inpxEntry struct {
    location       book.Location
    metadata       book.Metadata
    inferredVolume bool
}

func (directory *Directory) openINPX(ctx context.Context, location book.Location, inferredVolume bool) (*book.Book, book.Location, error)
```

In `internal/bookfile/open_7z.go`, add:

```go
func open7zMember(ctx context.Context, in io.ReaderAt, size int64, location book.Location) (*book.Book, error)
```

Share the existing format-specific member decoding with 7z. Existing sentinels `bookfile.ErrInvalidLocation`, `ErrArchiveMemberNotFound` and `ErrArchiveMemberAmbiguous` apply to both archive types. No new public interfaces or error sentinels are required. The private helpers needed to share archive parsing or format reason-first errors are implementation details.

**Contract stage:** add the typed field, key map contract, comment changes, signatures, compilation-only call-site migrations and `panic("not implemented")` stubs. Preserve all other implementation and tests. **Dev implementation files:** `internal/library/{directory,inpx}.go`, `internal/bookfile/{open,open_7z}.go`, `internal/tui/tui.go` (archive Recents/startup opening diagnostics only), and the vendored decoder's `reader.go`, `struct.go`, `types.go`, and `internal/zstd/reader.go` for the one-member lifetime, directory mode and checksum contracts. **QA files:** `internal/library/inpx_7z_test.go`, `internal/tui/inpx_7z_test.go`, and if necessary narrow updates to existing tests asserting a changed contract. Use small real 7z fixtures embedded in tests; generating fixture bytes is allowed, but normal test execution must not invoke an external archiver, access a user's library or download fixtures.

## 3. Execution rules and invariants

### Location discovery and selection

1. If schema lacks `FOLDER`, compute the nominal `.zip` path by the existing `.inp` replacement rule, set `inferredVolume` true, and keep the original relative key (`nominalPath + "\x00" + member`). Do not check whether either archive exists while indexing. If schema has `FOLDER`, keep standalone path behavior for empty/directory values. Treat a non-directory-form `FOLDER` ending in `.7z` or `.zip` (case-insensitive) as an explicit archive path. Preserve the path spelling, including extension and case. A trailing slash denotes a directory even if the directory name ends in `.7z`. Explicit paths never add a fallback. Honor the existing path safety and host representability checks.
2. Save the inferred-volume bit alongside the entry key. Existing first-usable-row deduplication remains by the declared or nominal key, without inspecting storage. Standalone entries have no fallback. The selected INPX entry's key remains stable across refreshes and if the user later provides or removes one of the volume formats. Search indexes and status are not mutated by opening a book.
3. For an INPX snapshot, `OpenWithLocation` first checks the opaque ID and context exactly as before. Call `openINPX` with the snapshot's relative location and fallback bit. Try the nominal or explicit path through the existing no-follow rooted opener. Only an inferred `.zip` and an `os.ErrNotExist` failure from the rooted filesystem **open** allow a second attempt. Replace the final `.zip` in that same path with `.7z` (literal lowercase); do not change the directory or member. Use the same no-follow rooted opener. No fallback on a corrupt ZIP, an error opening its member, a missing member, nonregular volume, permission failure, symlink error, invalid entry, or cancellation. In particular the `os.ErrNotExist` wrapped by `ErrArchiveMemberNotFound` is not a volume-open error. Do not retry after an explicit path fails, and do not look for other files or formats. Return context errors in preference to data errors when already canceled.
4. Stat and verify the chosen handle is regular as before, then decode from that file without reopening it. Close it in all cases. Return the **actual** absolute path (ZIP or 7z) and exact member on success. Return nil book and zero location on failure. Preserve underlying errors under `errors.Is` and `errors.As`. When both inferred candidates are absent, the error matches `os.ErrNotExist` and includes both candidate basenames; otherwise report the error for the relevant attempted volume. Existing ordinary filesystem opens are unchanged.

### Decoding and reading history

5. `bookfile.OpenLocation` and `OpenLocationFile` accept `.zip` and `.7z` (case-insensitive) only for nonempty valid members. Member format stays case-insensitive FB2 or EPUB. Match the regular member by its exact full slash-separated `Name`, case-sensitively; never match by basename, member index or folded case. Ignore directories, including those identified only by 7z header stream flags. Match `ErrArchiveMemberAmbiguous` for multiple regular matches, and both `ErrArchiveMemberNotFound` and `os.ErrNotExist` for no match. Check for the native 7z signature at byte zero, then parse the 7z format with its decoder. A ZIP renamed to `.7z`, including one containing a stored native 7z file, is not a valid 7z. Recognize PPMd (the reported Flibusta codec) as well as the existing 7z codecs. Do not add a standalone `.7z` format to CLI, file browser, `Format`, `Open` or `ReadMetadata`.
6. Use the already open file as an `io.ReaderAt`. Check context before and after archive open, during member lookup, before and after opening/decoding the selected member, and give context errors precedence. The caller of `OpenLocationFile` retains file ownership. Close the selected member reader and any decoder opened for it even on errors and cancellation during initialization. In uncached mode a solid decoder must be closed immediately instead of being pooled; in particular no Zstandard worker may remain blocked on unused output. Verify the selected member size and, when defined, CRC32 (including a defined zero value) before success. Decode FB2 by streaming and buffer only the selected EPUB for random access; if needed, finish reading only that selected member to verify its checksum. Solid compression can require processing earlier data in the same block, but never drain later members or extract files to disk. Preserve decoder and filesystem error identities. Do not implement password or multi-part archive UI/workflows.
7. Recents and automatic resume reopen the persisted actual `book.Location` without using the INPX index, including its 7z path. Distinct members in the same 7z keep distinct history IDs, positions and progress. Existing ZIP history remains readable without migration. Explicitly opening a missing recent leaves the current reader state intact. Automatic startup with a missing volume or member starts with the empty reader, as before. No preferences, labels, or keybindings change.

### Error display

8. For INPX opens, present the actionable reason before archive path and member context so the existing results row can truncate the path, not obscure the cause. For a filesystem path error prefix with its underlying reason (for example `no such file or directory`, not `open /long/path...`). For member selection use the existing sentinel message first (for example `book archive member not found`). For invalid/corrupt archives and decoder failures put the original cause first. Do not expose the opaque `path\x00member` key in normal open errors. Format archived book errors from Recents and resume with the same cause-first placement; preserve standalone/CLI error behavior. Preserve wrapped error identity rather than replacing errors with text. Keep the current library screen, selected result and reader book unchanged on failure, as before.

## 4. Behavior scenarios

| ID | Package | Given / When / Then |
| --- | --- | --- |
| TC-01 | library | An INPX without `FOLDER` and a matching solid `.7z` with an exact FB2 member, a same-basename decoy elsewhere, and an unrelated physical file. Lazy search returns INPX metadata without opening the volume. Open reads the exact FB2 contents, returns the full `.7z` location and no extracted file; changing archive availability and refreshing does not change the nominal ID. |
| TC-02 | library | Matching inferred ZIP and 7z with distinguishable titles. A readable ZIP wins. Subcases: a corrupt ZIP, a ZIP missing the requested member, a nonregular or symlink ZIP, and an explicit `.zip` locator with no ZIP never use the 7z. A pre-canceled request returns its context error. |
| TC-03 | library | Explicit path `collection.7Z` and a `FOLDER=portable.7z/` directory, with distinguishable contents. Correct explicit members (FB2 and EPUB) and the standalone file open; wrong case or wrong member directory returns the two required not-found identities. A native `.7z` path containing ZIP bytes fails even with a real same-stem ZIP. |
| TC-04 | library | An inferred entry in a deep, absent volume. Error wraps `os.ErrNotExist` and a path error, starts with the filesystem reason, includes both candidate names and no opaque key, and returns a zero location. An absent exact member from a valid 7z starts with the missing member reason even for a long path. |
| TC-05 | library | A regular `.7z`, a duplicate exact member name (fixture with deliberate duplicate entries), and invalid member syntax. Direct member-aware `OpenLocation` preserves ambiguity/validation, while `Format`, standalone `OpenLocation`, and directory fallback do not treat `.7z` as a supported standalone book. `OpenLocationFile` decodes the caller's handle even if `Location.Path` names a different archive; the handle remains usable by the caller. |
| TC-06 | tui | Open two distinguishable members through INPX backed by 7z; store distinct positions and reopen each location via the actual Recents path. Expect exact loaded contents, distinct history and persisted actual archive path/member. Use the existing normal reader state in a test. In the actual PTY smoke, repeat automatic startup with the last book and show a useful error in a narrow results row. |
| TC-07 | library | PPMd 7z storage and a solid Zstandard volume whose selected book ends before the solid block. Open the selected member from each without extracting or draining later members. A solid member decoder fixture also observes exact closure and the amount of data consumed before the later member. A renamed ZIP containing a stored 7z is rejected as a non-native archive. |
| TC-08 | library | A 7z directory without optional attributes and a same-named regular member. The directory alone is not a book; the pair opens the regular member without ambiguity. A 7z member whose altered payload is still valid XML fails checksum verification. A defined zero CRC fails for mismatched data while an absent CRC allows the same valid XML. |
| TC-09 | library | PPMd properties that overflow the rounded allocator size; a zero-substream folder before a populated folder; malformed archives missing stream data, declaring oversized substream counts or zero coder outputs, or pointing member/header data outside the packed region. Invalid data produces errors without panics or large allocations; the valid member after the empty folder decodes correctly. |
| TC-10 | library | A synthetic native archive with two dependent decoder steps. The first succeeds; the second returns an initialized closer plus an error, returns an error without a closer, or cancels context with either a successful or failed initialization. In each case every owned decoder closes once, the primary error or context cancellation is returned, and no content is returned. |

For final verification use a small fixture containing the real affected Flibusta row and its corresponding real 7z volume, without walking or indexing the entire user collection. Open `186056.fb2` through the TUI and reopen from history. Verify production `Run` starts the empty reader for a journaled missing archive and a journaled missing member. The user volume is read-only input for this verification.

## 5. Out of scope

RAR, TXT, multi-part and password-protected archives, transcoding or renaming user volumes, discovering books absent from INPX, altering filesystem-library behavior, changes to library keys/history schema beyond the actual persisted archive path, and changing the minimum Go version.
