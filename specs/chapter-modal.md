# Chapter modal

## 1. Context and locked assumptions

`c` opens a standalone `[Chapters]` modal from the reader. Remove `[Chapters]` from the `o` dialog. Keep the existing table of contents, chapter list, preview, search and jump behavior, and the `c` shortcut to the launch directory inside `Open Book`. An unloaded reader ignores `c`. A loaded book without headings or usable navigation targets can still open the modal and see `No chapters`.

## 2. Go contracts

The module is `ader`; the Go package is `ader/internal/tui` (`package tui`). Use the existing `*gocui.Gui`, `*gocui.View`, `chapterDialog`, `chapterEntry`, `Theme`, and view helpers; the terminal event loop already provides testable keyboard and rendering integration. No new public types, I/O ports, or sentinel errors are needed.

Add `chapterModal *chapterDialog` to `reader` in `internal/tui/tui.go`. `nil` means closed. In `internal/tui/chapters.go` add:

```go
const (
	chapterView            = "chapters"
	chapterDialogMinWidth  = 8
	chapterDialogMinHeight = 7
)

func (r *reader) openChapterDialog(g *gocui.Gui, v *gocui.View) error
func (r *reader) closeChapterDialog(g *gocui.Gui) error
func (r *reader) bindChapterDialog(g *gocui.Gui) error
func (r *reader) drawChapterDialog(g *gocui.Gui, theme Theme) error
```

The contract phase scaffolds these methods with `panic("not implemented")`, leaves existing flows connected for compilation, and does not change tests. In the implementation phase migrate the existing chapter helpers to `reader.chapterModal`. Remove `chaptersTab` and `bookDialog.chapters` from `open.go`; change the internal helper to `availableBookTabs(hasRecents, hasLibraries bool) []bookTab` and migrate all its callers. Implementation files: `chapters.go`, `open.go`, `tui.go`, `help.go`, `narration.go`, `pages.go`. Tests: `chapter_modal_realgui_linux_test.go`, `open_test.go`, `library_dialog_test.go`, `narration_test.go`; the existing real-GUI helpers can be reused. Use `gocui.ModNone` for the new reader shortcut and modal keybindings.

## 3. Execution logic and invariants

1. Route lowercase `c` through the reader's existing modal-aware key path. Ignore it with no book or below the modal's minimum size. Do not stack Chapters with the book dialog, library UI, theme picker, voice setup or help. Keep those surfaces' existing handling of `c`. With an eligible reader, initialize a fresh `chapterDialog` using `initialChapterDialog`: select the first chapter starting on the current page; otherwise choose the latest chapter on an earlier page, or the first chapter if none. Focus Chapters in the opening callback so queued keys cannot act on the reader. Opening and selecting list rows must not write progress or change reader position.
2. Center one rounded `[Chapters]` frame. Use outer width `min(w, 88)` and height `min(h, max(8, h*3/4))`, where `w` and `h` are terminal dimensions; the frame title replaces the tab row and there are no tab labels. Use `Enter - Select`, `/ Search`, and `Esc - Close` in its bottom frame. Fit the existing chapter-list padding from the top frame and retain at least one selectable list row plus the message/scroll-indicator row. Use `min(10, interiorRows-2)` rows for the framed `[Preview]`; if this is less than four, omit the preview and reclaim the space for the list. If there are no chapters, omit the preview and render `No chapters`. The preview's bottom frame sits immediately above the modal's bottom frame. Preserve the theme colors, title and dotted-page leaders, selection scrolling, chapter page calculation, preview formatting, and blank first preview row. Redraw with updated chapter page numbers when the reader reflows. Hide underlying page image placements while Chapters is open, as with `Open Book`.
3. Up and Down clamp selection to the available chapters; they do not move selection while editing the search prompt. `/` opens a fresh regex prompt; ordinary printable runes (including bound reader letters such as `c`, `o`, `q`, `l`, `t`, `j`, `k`, and `s` when speech is configured), Space, and both Backspace variants edit only the query. Unicode Backspace removes one rune. Enter at the prompt performs the existing case-insensitive forward/wrapping search; `n` and `N` repeat forward and backward when the prompt is closed. Keep existing handling of empty patterns, `Invalid search pattern` and `Pattern not found`. `?` opens contextual help, including during search. Tab, Shift+Tab, Left/Right and Page Up/Down in Chapters do not switch tabs, turn the underlying page or seek narration. Space outside the search does not toggle narration. Ctrl+C keeps existing quit semantics.
4. Without the search prompt, Enter selects the highlighted chapter using the existing `goToPage` path (including position persistence and stopping narration); if there are no chapters, Enter does nothing. Propagate a progress write error as before, with no position update or successful modal close. On successful selection or Esc (even while editing), clear the chapter state, delete both chapter and preview panes and their frames, and restore reader focus. Esc does not perform a jump or save a position. A resize below 8 columns or 7 rows closes Chapters the same way, also dismissing its contextual help if open. Growing the terminal does not reopen a dismissed dialog.
5. Reader help advertises `c` when a book is open. The chapter list help describes navigation, search and closing, not book tabs or directory shortcuts. During search show the existing search help. Closing help with `?` or Esc returns to Chapters with its selection and search preserved, not to the underlying reader. When help is visible, do not edit the prompt or select a chapter through it.
6. `o` opens only available `[Recents]`, `[File System]`, `[Libraries]` in that order. Recents requires history, Libraries requires registered libraries, and File System is always available. Tab and horizontal arrows cycle through those tabs. Preserve book-dialog errors, browse state and list layout. In any Open Book tab `c` still switches to File System and browses the launch directory. All book controls operate independently of Chapters; in particular `a` continues to start library registration only in File System.

## 4. Behavior scenarios

| Scenario | Given | When | Then |
| --- | --- | --- | --- |
| TC-01: Opening, preview and cancel | A loaded multi-chapter book at a known page in a normal-sized terminal | Press `c`, move Down and Up, then press Esc and reopen | A standalone `[Chapters]` pane is focused, list rows show page numbers, the preview tracks selection, and there is no `[Open Book]` pane. Cancel clears both chapter panes and frames and returns to the unchanged reader; reopen selects anew from the reading page. |
| TC-02: Search and chapter jump | A loaded book with distinct titled chapters | In Chapters use `/`, search using reader shortcut letters, Space and Backspace, press Enter, repeat with `n` and `N`, then press Enter again | Search characters do not trigger shortcuts. Search and repeats update selection without navigation. The final Enter closes the panes, focuses the reader and saves precisely the matched heading position. |
| TC-03: Empty states | An unloaded reader and a separate loaded book with no entries | Press `c` in each; in the loaded case press Enter, then Esc | An unloaded reader stays unchanged; the loaded case shows `No chapters` without a preview. Enter does not save or close; Esc returns to the reader. |
| TC-04: Contextual help and modality | An active chapter search in a loaded reader | Type reader shortcut characters, open and dismiss `?` help, try reader page and phrase keys, then cancel with Esc | Help describes chapter search, leaves the input intact, and returns focus to Chapters. No book, theme or quit command, page turn or narration seek comes from those keys. Cancel during search leaves the reader position unchanged. |
| TC-05: Terminal resize | Chapters is open with a preview and a known reading position | Shrink to a height that fits only the chapter list, then below the minimum, then restore the original size | First the preview disappears while Chapters remains usable, then both chapter panes/frames are gone and focus returns to the reader. Resize writes no reading progress and does not reopen Chapters on growth. |
| TC-06: Book dialog separation | Book-dialog combinations with and without history and libraries, including a loaded reader with both | Press `o` and cycle the available tabs; press `c` in `Open Book` | Chapters never appears in the tab labels or order. The expected first tab is focused and cycling wraps. `c` switches to File System at the launch directory without opening Chapters. |

Retain the existing tests for chapter target resolution, search wrapping and page numbers after reflow. Migrate the old three-argument book-tab tests to observable tab combinations without relying on the obsolete signature. Remove the chapter-search portion from the library registration case (covered here); adapt the narration case from the old chapter tab to standalone chapter modality. Verify the actual modal and key routing in a PTY.

## 5. Out of scope

New formats, table-of-contents extraction rules, regex behavior, progress or narration semantics, chapter layout settings, and new library or book-browser features.
