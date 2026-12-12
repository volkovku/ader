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
| READ-07 | Press `c` with a book open to show a centered chapter dialog. Stack the framed `[Chapters]` and `[Preview]` panes vertically. The preview is 10 rows high including its frame. The chapter list uses the remaining height. Use rounded frames in the theme's focus color. Each label starts at the upper left of its frame. Configure the dialog width and height independently as percentages of one reading page's width and height. Both default to 90%. Configure the four inner chapter-list margins independently. Each defaults to 1. |
| READ-08 | List chapter titles in reading order with dotted leaders and right-aligned starting page numbers from the current reading layout. Keep the highlighted entry visible as Up and Down change the selection. Keep the last interior row for the chapter-list footer. Show ↑ and ↓ at the right edge when more entries are available above or below. Preview the selected chapter from its heading using the active book theme and the preview pane's available text area. Leave exactly one blank row between the preview's top frame and the chapter heading. |
| READ-09 | Press `/` to enter a case-insensitive regular expression. Enter runs the search forward from the selection with wraparound. `n` repeats forward and `N` repeats backward. Report an invalid pattern or no match in the list pane. With the search prompt closed, Enter opens the selected chapter's page. Esc dismisses the dialog and keeps the previous reading position. Left-align `Enter - Select` and `Esc - Close` in the bottom frame. |

| Key | Action |
| --- | --- |
| Right arrow or Page Down | Next page or spread |
| Left arrow or Page Up | Previous page or spread |
| `l` | Toggle single page and spread |
| `t` | Toggle dark and light |
| `c` | Open the chapter dialog |
| `q` or Ctrl+C | Quit |

## Terminal acceptance checks

1. Launch `go run ./cmd/ader` at 81 columns by 24 rows. The spread uses 40 and 41 columns. The footer has its own rounded top edge immediately below both page frames. The empty screen has no page numbers or progress counter.
2. Open a book with at least five pages. The first spread shows page numbers 1 and 2 and progress beginning with `[1/`. Press Page Down. The spread shows 3 and 4 and progress begins with `[3/`. Page Up returns to the first spread.
3. Press `l`. The single page is centered with its number on the right. Resize the terminal and check that the passage remains visible and the footer reflects the new pagination.
4. Use a theme with page numbers disabled. Check that their row returns to the text area and that footer progress remains visible. On an odd final spread, the unused right page has no number.
5. Press `t` twice. Both themes render the same book and the second press restores the starting palette.

6. Open an FB2 book with several chapters, press `c`, and check the dotted leaders and page numbers. Move down and verify that the preview shows the selected heading with one blank row above it. Press Esc and check that the reader stays on the original page.
7. Open the dialog again and enter a chapter title or pattern after `/`. The first Enter selects the match and updates the preview. The second opens the page shown beside the title. Change the reading layout and confirm that reopening the dialog uses the new page numbers.

The automated footer tests cover right alignment, narrow widths and the empty state. Pagination tests cover retaining a passage during resize. Chapter tests cover page numbers after reflow and search wraparound. [Footer tests](../internal/tui/footer_test.go) · [Pagination tests](../internal/tui/pages_test.go) · [Chapter tests](../internal/tui/chapters_test.go)
