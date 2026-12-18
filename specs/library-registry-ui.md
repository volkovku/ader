# Library registration in the book dialog

## 1. Context and assumptions

The book dialog can register the directory currently displayed on `[File System]`. A separate modal shows the directory and accepts an optional library name. The dialog also presents the user registry on `[Libraries]`.

## 2. Go contracts

In module `ader`, package `ader/internal/tui`, append `librariesTab` after `filesTab` in the `bookTab` constants in `open.go`. Change `availableBookTabs` to `func availableBookTabs(hasBook, hasRecents, hasLibraries bool) []bookTab`. Add these fields to `bookDialog`.

```go
registry      libraryRegistry
libraries     []library.RegistryEntry
librariesList openList
libraryAdd    *libraryAddDialog
```

In `internal/tui/library_dialog.go`, define the following contracts. `library` is imported from `ader/internal/library`.

```go
const libraryAddView = "add-library"
const libraryAddMaxWidth = 80

type libraryRegistry interface {
    Add(ctx context.Context, path, name string) error
    List(ctx context.Context) ([]library.RegistryEntry, error)
}

type libraryAddDialog struct {
    path, name, message string
    pathScroll *fileScroll
}

func (d *bookDialog) loadLibraries() error
func (d *bookDialog) beginLibraryAdd()
func (d *bookDialog) cancelLibraryAdd()
func (d *bookDialog) saveLibraryAdd() bool
func (m *libraryAddDialog) edit(key gocui.Key, ch rune)
func (m *libraryAddDialog) pathLine(width int) string
func (m *libraryAddDialog) drawForm(view *gocui.View) error
func libraryInputBackground(foreground, background gocui.Attribute) gocui.Attribute
func libraryLabel(entry library.RegistryEntry) string
func (r *reader) bindLibraryAdd(g *gocui.Gui) error
func (r *reader) drawLibraryAdd(g *gocui.Gui, theme Theme) error
```

Use the existing gocui interfaces, pane rendering and scroll state. Tests use `internal/tui/library_dialog_test.go`, with the existing tab tests updated in `internal/tui/open_test.go`. Manual registry doubles live in test files.

## 3. Execution logic and invariants

1. When opening the book dialog, load the registry with `List`. If no registry port has been assigned, lazily construct one with `library.NewRegistry`. Use `context.Background()` for local registry calls. Reset the library list, selection and scroll origin on opening. If the registry is unreadable, keep the dialog usable, omit its Libraries tab, and pass the error to the dialog's existing message row when a directory or history error has not already occupied it. A later opening can retry.
2. Available tabs are Chapters if a book is loaded, Recents if there are recent books, File System, and Libraries if the current registry list is nonempty. Use this order for the initial tab and cycling. Libraries uses the existing list padding, highlight, Up/Down behavior and independent selection and scroll origin. Enter on Libraries has no action. The existing `c` dialog shortcut still goes to File System. Show the Libraries tab label and list navigation in help, and show `a` with its add-library purpose in File System help and its footer.
3. Use the exact nonempty name for a named entry, and `DIR: ` followed by its absolute path for an unnamed entry. Sanitize controls at display time with the existing display helper. Sort rows by the displayed labels using ascending lexicographic Go string comparison, then by absolute path. Display one clipped label per row using terminal cell widths.
4. On lowercase `a` with no modifier in File System, open the add modal for the successfully browsed directory in `d.dir`. If it is empty, do not open a modal and show `No current directory` in the book dialog. Resolve the saved directory with `filepath.Abs` and show a resolution error in the book dialog if necessary. Capture this absolute path for the full modal lifetime. The selected file, selected directory and parent row are irrelevant to registration. In chapter search, `a` is a search character, as before. Outside File System and chapter search it does not open the modal.
5. Center a seven-row modal titled `[Add Library]` over the book dialog, with outer width equal to the smaller of the terminal width and 80 columns. Keep the existing Enter/Esc footer and the existing minimum terminal size. Its five interior rows in order are a blank row, the `Name:` label and input on the same row, a blank row, the `Directory:` label and absolute path on the same row, and a blank row that shows the error when a save fails. Give each populated row one left margin cell. Use `Name:      ` and `Directory: ` so both values start in the same column. If the view has fewer than 16 interior columns, use the aligned compact labels `N: ` and `D: `. Leave one cell to the right of the values.
   The name starts empty. Paint the entire input rectangle with one theme-derived background, including the typed name and the remaining space cells. Render the name with the plain view foreground, with no underline or placeholder underscores. Restore the normal modal background after the field so the label, margin, directory and error keep the modal colors. Derive the field background by blending each xterm RGB component from the modal background one-fifth of the way toward the modal foreground and selecting the nearest fixed xterm color via `nearestXtermColor`. Use integer division after summing the weighted components. If either attribute is outside the unstyled xterm range 1 through 256, or the nearest color equals the modal background, use grayscale index 239, using 237 instead when the background is already 239. Place the cursor on the first spare space or, if the displayed name fills the field, on the right margin immediately after it. Use the existing Unicode-safe visible name rendering and preserve the original stored name.
   The Directory label stays fixed. If the path exceeds the available value width, scroll only the path within that width with the same initial/end pause, step intervals, and Unicode handling as the File System row. Keep separate modal scroll state, restart when the width changes, stop when the modal closes, and ignore queued stale ticks. When the terminal shrinks below the existing minimum book-dialog size, discard the modal and close its parent dialog using the ordinary resize behavior.
6. While the modal is active, it owns input. Printable Unicode characters, including the reader's letter shortcuts and `?`, enter the name. Space enters a literal space. Either Backspace key removes the last UTF-8 rune. Ignore navigation keys in the modal. Clear a displayed add error when the name is edited. Display a cursor at the end of the visible input and keep the end visible as it grows. Preserve the existing global Ctrl+C quit behavior. Restore focus to File System and hide the input cursor when the modal closes. Esc discards the input and does not call the registry.
7. Enter calls `Add` with the captured path and the name verbatim. If the call fails, keep the modal, name, and path and show the error in the modal. If it succeeds, add the new entry to the current in-memory list, re-sort, and enable the Libraries tab immediately. Stay on File System with its current directory and row selection. Dismiss the modal and stop its animation on success. The next opening of the book dialog reloads the full registry.
8. Use the GUI event loop for all view changes and state updates. As with File System animation, timer callbacks use `Gui.Update` and check state identity on the event loop before advancing. Clean up the modal scroll timer when the reader exits.

## 4. Behavior scenarios

| ID | Given | When | Then |
| --- | --- | --- | --- |
| TC-01 | A registry with zero entries, followed by one with named and unnamed entries | Load the registry and evaluate tabs for each combination of book and recent history | Libraries appears last only for a nonempty registry. Labels and sorting follow the display rules. |
| TC-02 | File System is browsing an absolute directory and a different subfolder is selected | Start registration, enter a name including Unicode, spaces and a Backspace, then save | The modal captures the current directory and starts with an empty name. The registry receives the captured directory and edited name. Libraries appears immediately, and File System retains its selection. |
| TC-03 | Registration is active with an empty name, or with a typed name that has not been submitted | Save the empty name, and cancel a separate registration with text | The empty name is stored literally and displays with the prefix. Cancellation never writes or mutates the list. |
| TC-04 | A registration where the registry rejects the write, plus a separate case where list loading fails | Save, then edit the name and retry. Load the unreadable registry. | An error keeps the modal and input available, editing clears the error, and a successful retry closes the modal. An unreadable registry returns its error without a stale Libraries list. |
| TC-05 | Recents, an active chapter search, File System with no current directory, and Libraries with multiple rows | Try to start registration outside File System, use the relevant chapter shortcut, invoke registration with no directory, and move or press Enter in Libraries | Registration is limited to File System with a directory. The chapter search accepts `a`. Libraries selection is independent, and Enter leaves the selection, tab and current book unchanged. |
| TC-06 | A narrow modal displaying a long path containing wide Unicode characters | Render the modal path row, advance the existing scroll state to the final segment and wrap it to the start, then render with enough room for the full path | Every visible segment fits its width, the visible path changes without modifying the captured path, and a fitting path is shown in full. |
| TC-07 | An active add modal in the running reader | Type registered global shortcuts and spaces, then use Esc or Enter. Resize a separate active modal below the dialog minimum. | Modal input receives the characters without affecting reading, narration, help or navigation. Modal dismissal returns focus to the book dialog, and the too-small terminal closes both panes. Verify actual pane layout and keyboard focus in a terminal in addition to exercising the modal editor in Go tests. |
| TC-08 | An active add modal with a path that fits and normal terminal width | Draw the empty form, type a name with a wide rune, and draw again with a save error | The Name and Directory values start in the same column on the specified rows. The filled and empty parts of the input have the same contrasting background, with plain text and spaces respectively. The cursor follows the visible text and the error occupies the final interior row. Verify the cell styling in a terminal render. |
| TC-09 | An active add modal in a terminal at least 80 columns wide, then at smaller supported widths | Inspect its frame, resize, and render the compact form with an overlong path and name | Width is capped at 80 and clamps to the terminal on resize. The compact labels keep both values usable at minimum width. The cursor stays in the field or right margin, and an animated path never overwrites its label. Verify frame width with a terminal render. |
| TC-10 | The modal colors of dark and light presets, and terminal-default colors | Select a background for the name field | The selected background moves toward the text color and differs from the modal background in both themes. Terminal-default attributes use the fixed grayscale fallback. |

## 5. Scope

This feature covers registration and listing in the book dialog. Library browsing, opening, renaming and deletion are outside this TUI feature.
