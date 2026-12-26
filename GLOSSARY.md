# Ader glossary

Ader is a terminal book reader. It opens FB2, EPUB, and MOBI books, searches local library catalogs, remembers reading positions, and reads books aloud.

## Book and reader

**Logical book** — The imported content in reading order, with bibliographic information, semantic blocks, inline formatting, a table of contents, and embedded resources. FB2, EPUB, and MOBI use the same model. See [book model](internal/book/book.go).

**Book metadata** — The title, authors in source order, series name, and series number used to list a book. File browsing and filesystem indexing can read these fields separately from the reading content.

**Series number** — A book's optional position in a series. Ader compares positions numerically, including decimal and hierarchical positions. A named series may use leading zeros in its result labels while retaining the original metadata for matching and sorting.

**Book location** — The file path and optional exact archive member name used to reopen a book. Locations returned by a library or read from history use an absolute file path. For a single-FB2 ZIP opened as an ordinary file, the ZIP itself is the location.

**Table of contents** — The ordered hierarchy of labels and targets inside a logical book. EPUB targets come from publication navigation. MOBI targets come from the NCX index or the designated HTML contents list. Ader uses headings when no navigation target resolves.

**MOBI file position** — A byte offset in the original uncompressed Mobipocket markup. The importer maps it to a book-wide target before converting the text to UTF-8. Ader saves the corresponding logical reading position.

**Navigation** — The reader’s menu for Chapters, Bookmarks, Recent books, File System, Library, Themes, and Exit. It closes when a destination opens.

**Recent books** — The dialog that lists each previously opened book once, most recently opened first, with its saved reading progress.

**File System** — The dialog for browsing folders and supported files. It also registers the current folder as a library.

**Favorite directory** — A saved absolute directory path shared by File System and export Folders. Distinct paths through symlinks can refer to the same folder. Favorites are available without an open book and persist in the reading journal.

**Favorites** — The searchable list of saved directories. Opening an entry browses it in the originating picker. Removing an entry deletes the saved path from the list.

**Library** — The dialog that lists registered libraries. Opening one shows its catalog.

**Chapters** — The standalone chapter modal for the current book. It shows a chapter list with start pages from the current pagination and a preview of the selected chapter. Its search is a case-insensitive regular expression over chapter titles.

**Internal link** — A reference to a destination in the current book. A **link occurrence** is one linked label identified by its logical source range. Repeated labels can point to the same destination. The **link preview** highlights the selected occurrence and shows a tooltip with its number on the visible spread and up to three lines of the destination passage.

**Back and Forward** — Session-local navigation between positions visited through links and Chapters. Back returns to the passage before a jump. Forward returns to the passage left when going back, including any reading since the jump. Opening a book starts a fresh history.

**Book search** — The reader’s regular expression search over the current book’s clipboard source. A **match** is a half-open UTF-8 byte range in that source. Editing the query shows the first match on the reader page. The first Enter opens the **search preview** with the chapter, excerpt and result number when space allows. The second saves the position of the first visible matched character. Canceling returns to the original reading position.

**Confirmed search** — The latest query that opened a preview for the current book. The reader’s `n` and `N` shortcuts reopen its first or last visible match, wrapping through the book when the visible pages contain no match. The **result number** counts occurrences from one in source order.

**Bookmarks** — The current book’s saved passages, in reading order. The dialog shows the page at each passage’s start and previews the selected text. Search matches the full passage.

**Page** — A unit of rendered book content in the current terminal layout. A **spread** shows up to two consecutive pages side by side, with the left page serving as the current page.

**Theme** — A set of presentation settings for text, pages, and dialogs, including typography, padding, colors, and page-number visibility. **Pagination** lays out the logical book for the active theme and terminal geometry. **Reflow** recalculates that layout while retaining the reading position. See [themes](internal/tui/ui/theme.go) and [pagination](internal/tui/reader/pages.go).

**Terminal cell** — A column position on a terminal row. A visible **grapheme cluster** can contain several Unicode code points and may occupy multiple cells.

**Reading position** — A zero-based UTF-8 byte offset into the logical reading text, with one separator byte between source lines. An optional row index distinguishes rendered rows that share the same offset.
_Avoid using “page number” for the saved position._

**Reading progress** — The percentage derived from the reading position and logical text length. The reader reports 100% once the last page is visible, including when it is on the right of a spread.

**Reading journal** — The per-user JSON Lines event log for book openings, position changes, bookmarks, confirmed themes, favorite directories, and file browser display preferences. The **history book ID** identifies one location in the journal. Distinct members of the same volume have separate histories. See [history](internal/history/history.go).

**Text selection** — A temporary range between a fixed anchor and a movable caret in book order. Caret stops fall on grapheme boundaries. The viewport highlights the visible part of the range.

**Bookmark** — A half-open UTF-8 byte range in the book’s source text. The range uses the same text as copying a selection, including preserved whitespace and excluding inserted decorations. The journal stores the range under the history book ID. A new bookmark replaces every intersecting range. Adjacent ranges stay separate. The reader derives its text and page from the current book and layout.

## Library and catalog

**Directory library** — A local catalog source rooted at a directory. Its source ID derives from the cleaned absolute root path. The source recursively scans supported book files in filesystem mode, or imports catalogs found directly in the root in INPX mode.

**Library registry** — The per-user list of saved directory paths and optional display names. A **registered library** is one saved path and its optional name. See [registry](internal/library/registry.go).

**Library entry** — An indexed book reference with metadata and a source-qualified opaque **entry ID**. The source and catalog key identify the entry used for a library open. An entry can exist before Ader has opened its book content.
_Avoid using “history book ID” for an entry ID._

**INPX catalog** — A ZIP-format index containing `.inp` tables and an optional `structure.info` column schema. It describes book metadata and locations. A readable catalog can contribute malformed-row warnings, and an unreadable companion catalog can contribute a skipped-file warning.

**Volume** — A ZIP or 7z archive holding book files referenced by an INPX catalog. A **member** is one file in the volume, addressed by its exact, case-sensitive, slash-separated name.
_Avoid using “INPX file” for the volume or “member basename” for its lookup key._

**Inferred volume** — A nominal ZIP path derived from an INPX table name when the schema omits `FOLDER`. Ader tries the corresponding 7z path only when the nominal ZIP file is missing at open time. An **explicit volume** comes from an archive path declared in `FOLDER` and uses that path directly. See [INPX import](internal/library/inpx.go).

**Index snapshot** — One successful, immutable publication of a directory library's entries, search and lookup indexes, and status. Status includes the indexed book count, completion time, catalog mode, and any INPX warnings. A successful empty catalog has a snapshot. A failed or canceled rebuild leaves the previous snapshot available.

**INPX index cache** — Session-local reuse of a library's last INPX snapshot, keyed by its registered path. On reentry, Ader compares the discovered INPX filenames and complete file fingerprints. **Reindex** forces a rebuild. A rebuild may show **Reading INPX** for catalog import and **Indexing** for search structure construction. See [directory indexing](internal/library/directory.go).

## Library search

**Library screen** — The search and browse view for one directory library. **All** searches title, each author, series name, and series number. **Title** searches the metadata title. **Authors** and **Series** return names for opening groups.
_Avoid using “General” for the All tab._

**Author group** and **series group** — All books sharing an author or series key after case and whitespace normalization. A group opens with its full book list. Typing searches book metadata within that fixed membership. An author and a series with the same name are separate groups.

**Book actions** — The menu for a selected library book. `Open book` reads its content. `Export` opens the format menu. Each `Go to <name>` action opens one of the book's author or series groups. Leaving a group restores its originating list and query.

**Book export** — A conversion from the selected library entry to FB2, FB2.ZIP, EPUB or classic MOBI. The **export document** combines a logical book with editable bibliographic metadata. The **export draft** holds the destination filename and the fields supported by the selected format. The **source location** identifies the actual file or volume used for the conversion.

**Search token** — A word unit drawn from consecutive Unicode letters, marks, and numbers. Search folds case and Russian `ё` to `е`. Exact group lookup uses its own name normalization and preserves the `ё` distinction.

**Book match** — A result with a distinct eligible occurrence for every query token. Eligible occurrences include exact matches, prefix completion for an unfinished final letter token, and bounded whole-word typo matches for sufficiently long letter tokens.

**Relevance** — Search ordering that prefers lower match cost, then a stronger phrase match within one metadata field, with stable ties. **Sort order** arranges eligible books by Author, Series, or Title in the library screen. See [search index](internal/library/search_index.go) and [book order](internal/library/book_order.go).

**Indexed count**, **match count**, and **shown count** — The indexed count covers every entry in the snapshot. The match count for a book query in the library screen covers all eligible entries in its scope. The shown count is the size of the returned list. The **result limit** is 500 for book queries and name searches. An unfiltered group lists every member.

**Book label** — The display text for a result row, typically `Author. Series #02. Title`. An untitled book uses its filename for display. **Match highlights** mark the displayed parts that explain the query match. A selected overflowing label can scroll horizontally while keeping the rating prefix fixed.

**Library rating** — An optional INPX score from 0 to 5, read from `LIBRATE` and rendered as a face and digit before the book label. Zero is a valid rating. The rating is display metadata.

## Speech

**Speech plan** — The versioned representation of logical book text prepared for synthesis. It contains sentences in reading order with source spans, phrases, pauses, and stress annotations. Export it with `-speech-plan`. See [speech planner](internal/tts/plan.go).

**Sentence source span** — A half-open UTF-8 byte range in the flattened text of the sentence's source block. The accompanying block path is a sequence of zero-based child indices starting in `Book.Contents`.

**Speech phrase** — A range within a sentence with an intonation and relative speaking rate. Phrase spans and internal pause offsets are measured in UTF-8 bytes within the sentence. A **pause** is a timing hint in milliseconds.

**Stress annotation** — A stressed vowel's byte offset and annotation origin. Explicit marks, Russian `ё`, a stress lexicon, or contextual resolution can supply stress.

**Piper voice** — The synthesis model and its companion configuration. Ader can choose a voice from book language and supports an explicit model override.

**Narration** — Live playback from the current page or spread. It highlights the spoken phrase and can advance pages as playback continues, saving reading progress. **WAV export** synthesizes a book to a PCM audio file. See [reader narration](internal/tui/narration/presenter.go).

## Relationships

- One book location opens one logical book and identifies one reading history. Pagination can produce different page numbers from the same saved position.
- One directory library publishes one active snapshot at a time. A snapshot can contain many entries and share them across its book, author, and series indexes.
- An entry can belong to several author groups and one series group. Filtering a group applies the book query to that group's membership before counting or limiting results.
- An INPX entry can retain its nominal ZIP key while opening a 7z volume. History records the actual volume and member, so Recent books can reopen it directly.
- A speech plan follows the logical book. Narration projects the current phrase onto the rendered pages.

## Example dialogue

> **Reader:** I resized the terminal. Why did the page number change?
>
> **Maintainer:** Reflow recalculated the page boundaries. The same saved reading position still identifies your passage.

> **Reader:** I opened an author group, then searched for a title. Does the search cover the whole library?
>
> **Maintainer:** It searches only the books in that author group. With an empty query, the group shows all of the author's indexed books.
