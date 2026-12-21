# Visible text selection

## Scope

The reader offers a temporary, keyboard-only selection of the text on the visible page or spread. This does not edit or copy text, turn pages, or change the saved reading position.

## Go contracts

- `internal/tui/text_selection.go` owns `textSelection`, `selectionRow`, `selectionStop`, and `selectionPoint`. The reader in `internal/tui/tui.go` holds `selection *textSelection`; nil means ordinary reading mode.
- `textSelection` has `rows []selectionRow`, `caret, anchor selectionPoint`, `goalColumn int`, `width, height, page int`. A `selectionRow` has `line, page, y int` and `stops []selectionStop`. A `selectionStop` has `offset, column int`. A `selectionPoint` has `row, stop int`, indexing the transient rows and their caret stops.
- `func selectionStops(text string, width int) []selectionStop` returns selectable caret positions in one formatted row, or nil if no text is selectable. Offsets are byte offsets in the formatted row; columns are zero-based view cells.
- `func (s *textSelection) move(key gocui.Key, extend bool)` updates the caret and anchor. `func (s *textSelection) span(line int) (start, end int)` supplies the half-open formatted byte interval to highlight on a rendered line; an empty interval draws no selection.
- The UI integrates through `func (r *reader) startTextSelection(g *gocui.Gui, v *gocui.View) error`, `func (r *reader) stopTextSelection(g *gocui.Gui, v *gocui.View) error`, `func (r *reader) drawTextCaret(g *gocui.Gui) error`, and `func (r *reader) bindTextSelection(g *gocui.Gui) error`. GUI failures use the reader's existing error path; no new I/O or error types.
- Reader implementation files: `text_selection.go`, `tui.go`, `help.go`, `pages.go`, `text_format.go`. The vendored `third_party/termbox-go` publishes an additional `ModShift Modifier` bit without changing existing key or modifier values; `third_party/gocui/keybinding.go` exposes it as `gocui.ModShift`. On Unix, `parse_escape_sequence` decodes xterm CSI `1;2A/B/C/D` as Shift plus the corresponding existing arrow. Windows console events mark Shift-only arrows without changing Shift+Tab or other keys.

## Behavior and invariants

1. In the reading view, lowercase `v` enters the mode with an empty range and places the caret before the first selectable cluster. If no visible row contains selectable text, it does nothing. Existing modal and input handling retains precedence. The reader's shortcut list advertises `v` when a book is open.
2. Build the selectable rows from the formatted text in view order: the left (or single) page top to bottom, then the right page top to bottom. Omit blank rows, image art, ornamental separators, frames, and page numbers. Ignore outer ASCII padding spaces; keep whitespace inside the text. Stop at the visible width, without selecting a partially clipped cluster. Place caret stops at grapheme boundaries using the renderer's cell geometry. If the end position lies just outside the text view, show the caret on the last cluster rather than outside the view.
3. Left and Right move by one stop, crossing rows and visible pages in reading order. Up and Down move to the preceding or following selectable row, targeting the rightmost stop at or to the left of the desired column, or the first stop if none qualifies. Repeated vertical moves preserve the desired column across short rows. At the ends of the visible text, movement clamps; it never turns a page.
4. Without Shift, Left and Right collapse a nonempty selection to its nearer boundary in the requested direction without another step. Other unshifted movement clears the range after moving. With Shift, the pre-existing anchor stays fixed, so reversal shrinks the range and can continue past the anchor. Highlight the visible text between anchor and caret in reverse video, coexisting with normal styling and narration. Caret movement and highlighting never change progress, the book, or the journal.
5. Esc clears the selection, hides the caret, and restores reader focus and ordinary shortcuts. While active, ordinary reading shortcuts do not change the page, open dialogs, or control narration; Ctrl+C still quits. If the terminal size changes or narration advances to a different visible page, clear the mode before drawing the new viewport. Ongoing narration is otherwise unaffected. The mode is never persisted.

## Acceptance scenarios

- **TC-01 — Caret geometry.** Given a padded line containing a combining sequence and a wide character, verify selectable stops, outer padding exclusion, and clipping without splitting a cluster. When a cluster would straddle a wrap, verify that it moves to the next row intact and remains selectable in one step.
- **TC-02 — Editor movement.** Given rows of unequal width on two pages, verify vertical goal-column retention, horizontal wrapping, both document bounds, Shift reversal across the anchor, and unshifted collapse/clearing. Only selectable text inside the visible rows is included in the resulting spans.
- **TC-03 — Real terminal.** Given a book spread on a PTY, verify `v` shows a caret on the first text row, all four xterm Shift-arrow sequences move/extend in the expected direction, highlighting is visible only in the selected cells, and the caret moves into the right page without changing progress. Check that regular paging is blocked until Esc, that Esc restores it and hides the caret, and that resize dismisses the mode. Verify empty reading, a viewport with only Unicode whitespace, and modal focus do not enter selection mode.
- **TC-04 — Narration.** Given a selection while narration is running, verify a highlight update within the viewport leaves selection intact and narration moving to a new viewport dismisses it without an extra progress write.

## Out of scope

Clipboard, editing, mouse selection, selecting into off-screen pages, extra navigation keys, persistence, and terminals that do not report distinct Shift-arrow input.
