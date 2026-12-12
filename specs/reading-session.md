# Reading session

## Requirements

| ID | Behavior |
| --- | --- |
| READ-01 | Start in two-page mode. A spread fills the terminal width and the height above the footer. Divide an odd width so the right page receives the extra column. In single-page mode, center the page horizontally. At narrow terminal widths, fall back to one page. |
| READ-02 | Draw rounded borders around each page and the footer. The bottom edge of each page and the top edge of the footer occupy consecutive, distinct terminal rows. The full-width footer uses three rows when space permits. |
| READ-03 | In an empty session, show the empty-book message and keyboard hints. With a book open, show one-based progress as `[current/total]` at the right edge inside the footer. In a spread, current is the left page. Give the counter priority over hints when space is limited. Omit it when the complete counter cannot fit. |
| READ-04 | Page numbers have an independent visibility switch and color. Place the number at the bottom left of a left page and bottom right of a right or single page, aligned to the padded text area. Only existing book pages receive numbers. With numbers enabled, measure bottom padding from the number row. With numbers disabled, measure it from the inside of the bottom frame. |
| READ-05 | Forward and backward move by the number of visible pages and stay within the book. Recalculate wrapping, page count and progress when layout or terminal size changes. Keep the previously visible reading passage on the new current page when reflowing text. |
| READ-06 | Use gocui for the terminal interface. The reader starts in the dark theme and cycles between the two Gruvbox themes. |

| Key | Action |
| --- | --- |
| Right arrow or Page Down | Next page or spread |
| Left arrow or Page Up | Previous page or spread |
| `l` | Toggle single page and spread |
| `t` | Toggle dark and light |
| `q` or Ctrl+C | Quit |

## Terminal acceptance checks

1. Launch `go run ./cmd/ader` at 81 columns by 24 rows. The spread uses 40 and 41 columns. The footer has its own rounded top edge immediately below both page frames. The empty screen has no page numbers or progress counter.
2. Open a book with at least five pages. The first spread shows page numbers 1 and 2 and progress beginning with `[1/`. Press Page Down. The spread shows 3 and 4 and progress begins with `[3/`. Page Up returns to the first spread.
3. Press `l`. The single page is centered with its number on the right. Resize the terminal and check that the passage remains visible and the footer reflects the new pagination.
4. Use a theme with page numbers disabled. Check that their row returns to the text area and that footer progress remains visible. On an odd final spread, the unused right page has no number.
5. Press `t` twice. Both themes render the same book and the second press restores the starting palette.

The automated footer tests cover right alignment, narrow widths and the empty state. Pagination tests cover retaining a passage during resize. [Footer tests](../internal/tui/footer_test.go) · [Pagination tests](../internal/tui/pages_test.go)
