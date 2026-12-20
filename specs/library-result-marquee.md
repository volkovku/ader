# Horizontal scrolling of library book results

## 1. Context and locked assumptions

The library results list keeps the rating and separator fixed while automatically scrolling the rest of the selected book's metadata if it overflows. As in the File System list, there are no new keys: Up/Down still navigate the list and the row already highlighted by the UI is the one that scrolls. A book with no rating still reserves the same prefix width. See [rating format and colors](library-result-rating.md) and [match highlights](library-result-highlights.md).

## 2. Go package layout and contracts

The module is `ader`, package `ader/internal/tui`. Add `resultScroll *libraryResultScroll` to `libraryScreen` in `internal/tui/library_screen.go`. In `internal/tui/library_result_scroll.go`, declare:

```go
const (
    libraryBookPrefixWidth = 8
    libraryBookMinBodyWidth = 4
    libraryBookNoRatingColor = 240 // Zero-based xterm-256 dark gray.
)

type libraryResultScroll struct {
    entry         library.EntryID
    label         library.BookLabel
    width         int // Width of the body only.
    offset, last  int // Indices into clusters, never UTF-8 byte offsets.
    display       []rune
    clusters      []libraryLabelCluster
    matched       []bool // Prepared match flags, indexed by display cluster; nil when unmarked.
    totalWidth    int
    timer         *time.Timer
}

func (s *libraryScreen) resetResultScroll(entry library.EntryID, label library.BookLabel, width int)
func (s *libraryScreen) stopResultScroll()
func (s *libraryScreen) scheduleResultScroll(enqueue func(func()))
func (scroll *libraryResultScroll) advance()
```

During the contract stage add the declarations and `panic("not implemented")` stubs, without routing existing flows into them. They are private; no exported contracts, dependencies, errors, or keybindings change. Reuse `fileScrollPause`, `fileScrollStep`, `libraryLabelDisplayRunes`, `paneCells`, and `libraryEnqueue`. Implementation files: `internal/tui/library_result_scroll.go`, `internal/tui/library_match_row.go`, `internal/tui/library_screen.go`, `internal/tui/library_sort.go` (stop on menu opening), and `internal/tui/tui.go` (existing cleanup path, only if not handled by `cancelSearch`). Existing private formatters may be factored to share styling and match-span handling; do not retain superseded rating-only rendering or add alternate application paths. The current headless results-pane drawing path must not arm a real timer by itself.

Test files: `internal/tui/library_result_scroll_test.go` and `internal/tui/library_result_scroll_realgui_linux_test.go`. Migrate existing UI assertions on the book rows, including `library_result_rating{,_realgui_linux}_test.go`; do not change unrelated tests, plain metadata assertions, or non-book rows. Reuse existing test GUI/style and Linux PTY helpers.

## 3. Execution logic and invariants

1. Every book row uses the prefix in [INPX ratings in library book results](library-result-rating.md), including ordinary non-INPX books. Count the fixed prefix as eight ASCII cells, excluding the existing plain pane margin. Use it when `width >= libraryBookPrefixWidth + libraryBookMinBodyWidth`; otherwise omit the entire prefix and give the body the full width. Width excludes the existing pane margins and the scrollbar column. Do not shift the scrollbar. All, Title, filtered and unfiltered author/series groups use the same path. Name lists, titles, footers, errors and loading/status text do not use a prefix or animate.
2. Only a selected, actually rendered book row in a completed list is a scroll candidate, including when the input has focus. No candidate while a book-action or sort menu is open or while no book row is visible. Use the already chosen `BookLabel`, not `SearchText` or a second matcher. Prepare its display representation after the same sanitization, NFC and grapheme conversion as match highlights. `resetResultScroll` receives the entry ID, book label, and available body cells. Keep the prepared state from redraw to redraw for the same entry, label text and width; a different entry/label/width starts at offset zero. Results replacement or group change invalidates the state even for the same entry and text. A fitting label is static (`last == 0` or nil state): do not schedule a tick. Do not prepare scroll layouts for unselected books.
3. For an overflowing label, `last` is the earliest grapheme boundary whose remaining displayed suffix fits within the body width, capped at the start of the final grapheme (never animate an extra empty frame after all content). At offset zero give the canonical clipped label (the existing trailing ellipsis behavior). Positive offsets show the maximal fitting leading sequence of whole display graphemes starting at that offset, with no synthetic ellipsis; a grapheme that does not fit remains outside the viewport. Never emit ASCII pieces of a rendered grapheme across horizontal window boundaries, half a wide terminal cell, or terminal controls from metadata. `advance` moves forward one grapheme, wrapping to offset zero after `last`. Avoid recomputing the full normalized display and grapheme mapping on each tick for a stable selection.
4. Scroll only the text to the right of the prefix (the existing `Author. Series. Title` or filename fallback). Match colors move with original label text using `BookLabel.Matches`, not shifted byte offsets or search over the visible substring; only fully rendered matched graphemes have the accent. Preserve full reverse selection through prefix, separator, body and padding. No styling leaks into the scrollbar, other rows or margins. Unselected rows keep existing static clipping with ellipsis as appropriate.
   Budget the clipping marker as rendered. When the single-glyph ellipsis `…` has an ambiguous two-column width, use the unambiguous ASCII `...` in book-result bodies; this avoids the extra continuation space emitted by the terminal backend for ambiguous glyphs. Do not emit a partial marker. Reuse the selected layout's cached total width and match flags; rendering a frame only walks its visible contiguous cluster range. Do not prepare a full-label match mask for static rows.
5. In production draw, schedule once for each active overflowing selection and at most one timer for the current state. Pause with the existing `fileScrollPause` (900 ms) at both start and end; use `fileScrollStep` (140 ms) for intermediate offsets. With a GUI queue, the timer callback enqueues an update only; the update checks that the current state pointer is still the exact state that scheduled it, clears its timer, and advances it. The next layout paints and schedules the next tick. Headless drawing can paint already set offsets without arming timers; tests may advance state explicitly. No use of time.Sleep or a continuous ticker in production.
6. Stop and discard prior state on actual selection changes, cancellation/replacement of results, group transition, entry or width change, when no row is eligible, and when the screen closes, resizes below its minimum, or the app exits. Menu opening makes the background row static; on dismissal start a fresh cycle when eligible. At a selection edge clamped movement does not restart the cycle. `stopResultScroll` stops a pending timer and clears the pointer; stale queued callbacks cannot advance a different row or update views directly. Selection, vertical scrolling, sorting, group restore, focus and search behavior stay unchanged apart from presentation.

## 4. Behavior scenarios

| ID | Package | Given / When / Then |
| --- | --- | --- |
| TC-01 | tui | A completed result with a selected rated book, an unselected unrated long book, and a query match beyond the initial visible label. Render and advance the selected viewport at body widths around the prefix threshold. Verify start/next/end/wrap, fixed rating and separator cells, selected reverse through padding, correct match color once text reaches the viewport, and unchanged static ellipsis on the other row. Include a wide Unicode glyph and a decomposed name; prove neither is split when moving/clipping, and no prefix cells are clipped or moved. In ambiguous-width mode verify the ASCII marker and the last-column scrollbar. |
| TC-02 | tui | Move off a scrolled selection and back, hold at a clamped list edge, change width, replace results/group, show a menu, and close. Confirm visible rows start from the beginning after invalidation, a fitting or ineligible row remains static, stale queued updates cannot advance a new active selection, and staying on the same row at a clamped edge continues the current cycle. Open and dismiss the actual Sort menu before the next layout; a tick from the old cycle must still be ignored. |
| TC-03 | tui | In the existing Linux PTY harness, initialize the production `reader` library results view from a small temporary INPX, with a selected book whose label exceeds its available body cells and another unrated book. Observe real terminal cells before and after the production timer ticks: fixed prefix characters/colors and separator, moving body and matching accents as applicable, and stable unselected row. Check the actual emitted stream in an ambiguous-width terminal configuration for the ASCII marker followed immediately by the last-column scrollbar. No catalog outside the fixture is read. |

## 5. Out of scope

Manual horizontal navigation, scrolling all books simultaneously, changes to the existing File System marquee, changing the width of the modal, new configuration, and changing rating import, search, ordering, selection, or opening rules.