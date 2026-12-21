# Ader reader specifications

Ader is a Go terminal book reader built with gocui. This baseline records the product decisions through commit `c121bb7`. Each specification gives the observable behavior, acceptance examples and a way to verify it.

| Capability | Specification |
| --- | --- |
| Launch, import and logical book model | [Book input](book-input.md) |
| Directory library and reindexing | [Directory library](library.md) |
| INPX discovery, catalog indexing and ZIP-member reading | [INPX directory libraries](library-inpx.md) |
| Opening books from 7z volumes, including repacked Flibusta collections | [7z volumes in INPX libraries](library-inpx-7z.md) |
| Saved directory libraries | [Library registry](library-registry.md) |
| Add Library input and library list in the book dialog | [Library registry UI](library-registry-ui.md) |
| Library search, browsing author and series books, and opening books | [Library screen](library-screen.md) |
| Indexed book count and navigation guidance for blank searches | [Library search empty state](library-search-empty-state.md) |
| Book action menu and shortcuts to an author or series | [Library book actions](library-book-actions.md) |
| Author, series, number and title in library book rows | [Library book result labels](library-result-label.md) |
| INPX ratings and colored faces in library book rows | [Library book result ratings](library-result-rating.md) |
| Automatic horizontal scrolling with a fixed rating prefix | [Library book result scrolling](library-result-marquee.md) |
| Highlight matching text in library book rows | [Matched text in library book results](library-result-highlights.md) |
| Book sorting and search result limits | [Sorting library book results](library-result-sort.md) |
| Book result count and scroll indicator | [Library result count and scroll](library-result-count-scroll.md) |
| Library indexing and centered loading indicator on open | [Library loading](library-loading.md) |
| INPX reading and indexing percentages with loading highlight | [INPX loading progress](library-loading-progress.md) |
| Session-only INPX index reuse and content-hash invalidation | [INPX index cache](library-inpx-cache.md) |
| Indexed library search and typo tolerance | [Library fuzzy search](library-fuzzy-search.md) |
| Word-level library matching and relevance | [Word-level library search](library-word-search.md) |
| Author and series search and book lookup | [Library author and series lookup](library-author-series.md) |
| Search within the selected author or series and restore the originating tab | [Author and series group search](library-group-search.md) |
| Page layout, navigation and progress | [Reading session](reading-session.md) |
| Keyboard selection on the visible page or spread | [Visible text selection](text-selection.md) |
| Standalone chapter list, preview and search | [Chapter modal](chapter-modal.md) |
| Typography, pagination and color | [Themes and typesetting](typesetting.md) |
| Text preparation for speech synthesis | [Speech planning](speech-planning.md) |

OMP workflow: [Protect Go tests during implementation](omp-dev-test-protection.md).

The reader imports FB2, ZIP archives containing FB2, and EPUB. Plain text remains a product goal.

The original theme decisions used yellow for titles and dark gray for page numbers. The current presets assign colors by presentation role. See TYPE-08 and TYPE-09 for the themes in the picker. The requested first-line indent is **4 cells**, while the shipped presets use **2**. See TYPE-02 for the acceptance target.

When changing a capability, update its requirement and acceptance example, then check the example against the implementation. Run `go test ./...` for the existing automated checks. The reading-session specification also gives terminal checks for geometry and keyboard interaction.
