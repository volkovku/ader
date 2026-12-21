# Reading session

## Requirements

| ID | Behavior |
| --- | --- |
| READ-01 | Start in two-page mode. A spread fills the terminal width and the height above the progress bar. Divide an odd width so the right page receives the extra column. In single-page mode, center the page horizontally. At narrow terminal widths, fall back to one page. |
| READ-02 | Draw rounded borders around each page. Reserve one unframed row below the pages for the progress bar. Below it, display one muted row with the author and title at the left, the `? - help` hint centered, and `Adre` with the build version at the right. Use the file name when the book has no title. |
| READ-03 | In an empty session, show the empty-book message and omit the progress bar. With a book open, fill the available progress width with `⣿`. Use a stronger color for the portion already read and a muted color for the remaining portion. Mark chapter starts at their logical text offsets with slightly stronger shades on both portions. End the bar with `[progress% current/total]`. Show two decimal places and right-align the percentage in a six-character field. Right-align the current page to the width of the total page count. Pad both fields with spaces. Calculate progress from the saved reading position, and show 100% once the last page is visible, including as the right page of the final spread. In a spread, display the left page as current. Give the complete counter priority when it fits. |
| READ-04 | Page numbers have an independent visibility switch and color. Place the number at the bottom left of a left page and bottom right of a right or single page, aligned to the padded text area. Only existing book pages receive numbers. With numbers enabled, measure bottom padding from the number row. With numbers disabled, measure it from the inside of the bottom frame. |
| READ-05 | Forward and backward move by the number of visible pages and stay within the book. Recalculate wrapping, page count and progress when layout or terminal size changes. Keep the previously visible reading passage on the new current page when reflowing text. |
| READ-06 | Use gocui for the terminal interface. On startup, apply the last confirmed supported theme from the journal, or Gruvbox Dark if none is saved. Press `t` to open the theme picker, sorted by display name. Up and Down preview the highlighted theme across the reader. Enter confirms and records that theme. Esc restores the theme that was active when the picker opened. |
| READ-07 | Press `c` with a book open to show the centered [chapter modal](chapter-modal.md). Keep the chapter list above the framed `[Preview]`. Use 10 rows for the preview when space permits, including its rounded frame in the theme's focus color. Place the preview's bottom frame immediately above the modal's bottom frame. At small terminal heights, prioritize the chapter list. Configure the four inner chapter-list margins independently. Each defaults to 1. Measure the top margin from the top frame. |
| READ-08 | List chapter titles in reading order with dotted leaders and right-aligned starting page numbers from the current reading layout. Keep the highlighted entry visible as Up and Down change the selection. Keep the last interior row for the chapter-list footer. Show ↑ and ↓ at the right edge when more entries are available above or below. Preview the selected chapter from its heading using the active book theme and the preview pane's available text area. Leave exactly one blank row between the preview's top frame and the chapter heading. |
| READ-09 | Press `/` to enter a case-insensitive regular expression. Enter runs the search forward from the selection with wraparound. `n` repeats forward and `N` repeats backward. Report an invalid pattern or no match in the list pane. With the search prompt closed, Enter opens the selected chapter's page. Esc dismisses the dialog and keeps the previous reading position. Left-align `Enter - Select` and `Esc - Close` in the bottom frame. |
| READ-10 | Append an event when a book opens and when the reader turns a page or selects a chapter. Reopening the same book path restores its last saved text position in the current pagination. A resize or layout change keeps the saved position and adds no event. |

| Key | Action |
| --- | --- |
| `j`, Right arrow or Page Down | Next page or spread |
| `k`, Left arrow or Page Up | Previous page or spread |
| `l` | Toggle single page and spread |
| `t` | Open the theme picker |
| `o` | Open the book dialog on its first available tab |
| `c` | Open Chapters when a book is open |
| `v` | Enter [visible text selection](text-selection.md) when there is selectable text |
| `s` | Start or stop reading the visible text aloud when a [Piper voice](speech-planning.md) is configured |
| `Space` | Pause or resume narration |
| `?` | Open or close the shortcut list for the reader, Chapters, chapter search, active book tab or theme picker |
| `q` or Ctrl+C | Quit |

## Reading history

The append-only journal is `$XDG_STATE_HOME/ader/history.jsonl` on Linux and other XDG systems. The default base directory is `~/.local/state`. On macOS it is `~/Library/Application Support/ader/history.jsonl`. On Windows it is `%LOCALAPPDATA%\ader\history.jsonl`, with `%USERPROFILE%\AppData\Local` as the fallback base directory. [XDG Base Directory Specification](https://specifications.freedesktop.org/basedir/latest/) · [Apple Application Support directory](https://developer.apple.com/documentation/foundation/url/applicationsupportdirectory) · [Windows known folders](https://learn.microsoft.com/en-us/windows/win32/shell/knownfolderid)

Each line contains one JSON object. A `book_opened` event has `type`, `book_id`, the normalized absolute `path`, and the book's metadata in `author` and `title`. Join multiple authors with commas and use an empty string for missing metadata. The journal reuses the ID for future opens of that path.

A `page_changed` event has `type`, `book_id`, an integer `position`, and a numeric `progress_percent`. The position is a zero-based UTF-8 byte offset into the logical reading text, counting one separator byte between source lines. A page turn records the destination page's starting position. When multiple rendered rows share that byte offset, an optional nonnegative `position_row` selects the row within that group, counting from zero. After reflow, use the last row at that offset if the saved row is beyond the group. A chapter selection records the start of its heading. Record 100% when the destination includes the last page and keep the destination offset for reopening. Otherwise, divide the offset by the logical text length, round to two decimals and cap the result at 99.99%. Empty text has zero progress until the last page is visible. Existing events without metadata, progress or a row still restore the saved position.

A `theme_changed` event has `type` and a stable `theme_id`. It applies to the whole reader, including sessions without a book. Previewing or canceling a theme leaves the journal unchanged. Restore the last theme whose ID is supported by the reader.

A `file_view_changed` event has `type` and a boolean `show_filename`. Restore the last saved file browser view at startup. With no saved view, show authors and titles.

When replaying the journal, skip malformed lines and events with invalid values. Use the remaining events to restore the reading position and preferences.

When a new record would grow the journal beyond 1 MB (1,000,000 bytes), replace it with a compacted JSON Lines file that includes the new record. Retain the latest opening for each distinct book path and the latest reading position for each retained book ID. Retain the latest theme and file view selections. Keep the retained events in their original order and skip malformed records. Serialize journal operations across running instances so compaction preserves concurrent updates.

## Terminal acceptance checks

1. Launch `go run ./cmd/ader` with an empty history at 81 columns by 24 rows. The spread uses 40 and 41 columns. The empty screen has no page numbers or progress counter, and the bottom row shows the help hint and version.
2. Open a book with at least five pages. The first spread shows page numbers 1 and 2 and a fixed-width counter such as `[  0.00%   1/120]`. Press Page Down. The spread shows 3 and 4, the completed portion brightens, and the counter reports page 3 without changing width. Page Up returns to the first spread.
3. Press `l`. The single page is centered with its number on the right. Resize the terminal and check that the passage remains visible and the footer reflects the new pagination.
4. Use a theme with page numbers disabled. Check that their row returns to the text area and that footer progress remains visible. On an odd final spread, the unused right page has no number.
5. Press `t` and move through the themes. Verify that the page, frame and footer colors change while the reading position stays the same. Press Esc to restore the starting theme. Open the picker again, highlight another theme, and press Enter to record it. Restart Ader and check that the chosen theme is active.

6. Open an FB2 book with several chapters and press `c`. Check that the standalone Chapters window lists dotted leaders and page numbers. Move down and verify that the preview shows the selected heading with one blank row above it. Press Esc and check that the reader stays on the original page. Press `o` and check that the book dialog has no Chapters tab.
7. Open the dialog again and enter a chapter title or pattern after `/`. The first Enter selects the match and updates the preview. The second opens the page shown beside the title. Change the reading layout and confirm that reopening the dialog uses the new page numbers.
8. Turn several pages or select a chapter, quit, and launch with no arguments in a terminal with different dimensions. Check that the last opened book appears and the page contains the saved passage. Open a different book and check that it has its own reading position and ID.

The automated footer tests cover right alignment, narrow widths and the empty state. Pagination tests cover retaining a passage during resize. Chapter tests cover page numbers after reflow and search wraparound. [Footer tests](../internal/tui/footer_test.go) · [Pagination tests](../internal/tui/pages_test.go) · [Chapter tests](../internal/tui/chapters_test.go)
