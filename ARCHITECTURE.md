# Ader architecture

Ader is a terminal book reader. Its interactive interface uses Model–View–Presenter (MVP), with feature packages under [`internal/tui`](internal/tui). [`cmd/ader`](cmd/ader) is the CLI entry point. The root TUI package composes the features, connects them to the application navigation stack, and runs the terminal event loop.

## Model, View, and Presenter

- **Model** provides the existing domain behavior. [`internal/book`](internal/book) and [`internal/bookfile`](internal/bookfile) represent and open books. [`internal/history`](internal/history) persists reading and UI preferences. [`internal/library`](internal/library) owns the catalog and search. [`internal/tts`](internal/tts) and [`internal/piper`](internal/piper) prepare and play speech.
- **View** translates terminal input into semantic actions and renders the feature state with `gocui`. It owns pane layout, focus, cursor behavior, keybindings, and terminal-specific rendering.
- **Presenter** owns the interaction state of its screen or tab. It handles semantic actions, coordinates domain operations and background work, and exposes the state needed for rendering. Presenter actions and navigation lifecycle can be exercised without opening a terminal.

Each screen, tab, and modal has its own View and Presenter instances. Routes with the same behavior can reuse a type while retaining separate instances and state. For example, each search tab has its own `LibrarySearchPresenter` and `LibrarySearchView` instances.

Prefix concrete type names with their feature or screen name so they are easy to find by plain-text search. Examples include `ChapterView`, `ChapterPresenter`, `BookFilesPresenter`, and `LibrarySortView`. Use names such as `ChapterPane` for terminal pane identifiers. The shared lifecycle interfaces are `navigation.View` and `navigation.Presenter`.

## Feature directories

Keep a feature's views, presenters, state, bindings, and feature-specific tests together. Keep shared composition, reusable terminal components, and cross-feature integration tests at their respective boundaries.

| Package | Responsibility |
| --- | --- |
| [`reader`](internal/tui/reader) | Reading position, pagination and reflow, page rendering, and book-wide text selection |
| [`links`](internal/tui/links) | Visible references, preview selection, diagnostics and tooltip controls |
| [`booksearch`](internal/tui/booksearch) | Current book query, background scan, temporary preview and excerpt |
| [`bookdialog`](internal/tui/bookdialog) | Recent books, the File System book host, and the registered Library list |
| [`favorites`](internal/tui/favorites) | Saved directory list, path search and removal question |
| [`filepicker`](internal/tui/filepicker) | Reusable file and folder navigation, presentation, and host actions |
| [`navigationmenu`](internal/tui/navigationmenu) | The reader’s Navigation modal and destination selection |
| [`libraryui`](internal/tui/libraryui) | The All, Title, Authors, and Series search tabs, groups, registration, sorting, and book actions |
| [`exportui`](internal/tui/exportui) | Library export format menu, folder picker, metadata editor and replacement question |
| [`chapters`](internal/tui/chapters) | Chapter list, search, preview, and selection |
| [`bookmarks`](internal/tui/bookmarks) | Saved passage list, search, preview, and selection |
| [`themepicker`](internal/tui/themepicker) | Theme preview and confirmation |
| [`help`](internal/tui/help) | Context-sensitive shortcut help |
| [`narration`](internal/tui/narration) | Playback, phrase navigation, and synthesis or download prompts |
| [`translation`](internal/tui/translation) | Selected-text translation, request lifecycle, and result scrolling |
| [`navigation`](internal/tui/navigation) | The terminal-independent route stack and lifecycle contracts |
| [`ui`](internal/tui/ui) | Shared terminal components, styles, and binding helpers |

## Menus

Use the shared [menu component](internal/tui/ui/menu.go) for every menu in the TUI. Navigation and Book actions show how to integrate it.

Each feature Presenter owns a separate `ui.Menu` instance, defines its items and handles the selected action. The component handles selection and scrolling. Extend it when a menu needs additional behavior. The View supplies the layout, renders the items with `Menu.Draw` and uses `ui.BindMenu` for Up, Down, Enter and Esc.

## Navigation and lifecycle

One [navigation stack](internal/tui/navigation/stack.go) owns the active route. Feature actions and automatic events such as resize or narration prompt changes drive explicit stack transitions. The stack starts with the reader.

| Transition | Presenter lifecycle | View lifecycle |
| --- | --- | --- |
| `Push` opens a child screen or modal | Suspend the parent and enter the child | Deactivate the parent, then activate the child |
| `Switch` selects a sibling tab on the same level | Suspend the old tab and enter or resume the selected tab | Deactivate the old tab, then activate the selected tab |
| `Pop` goes back one screen level | Exit the popped routes and resume the parent | Deactivate the child, then reactivate the parent |
| `Close` shuts down navigation | Exit all remaining routes | Deactivate the active View |

An active View installs its bindings and takes focus. Deactivation removes its bindings. The handoff happens within the transition, so the next key in the same terminal event batch reaches the newly active route.

The reader opens the navigation menu with `o` or `Esc`. The reader and menu share the destination shortcuts `c`, `B`, `r`, `f`, `L`, and `t`. The application presenter stops narration when the menu or a direct book destination opens and removes the menu before opening the selected destination. Chapters, Bookmarks, Recent books, File System, Library, and Themes are separate child routes of the reader.

`Esc` restores the parent route’s interaction state and focus. From Library, a catalog opens as a child route, and the catalog can open an author or series group. Closing the group restores the catalog query, selection, vertical scroll, and focus. Closing the catalog restores the selected library and list scroll. Switching catalog tabs preserves each tab’s state at the same stack level.

## Scrollable dialog lists

Chapters, Bookmarks, Recent books, File System, and the registered Library list share the viewport rules in [OpenList](internal/tui/ui/dialog.go). The active View measures the current terminal and reserves space for the frame, padding, and any prompt, diagnostic, or preview. Measure again for each page key so consecutive inputs use the current layout even before the next redraw.

The Presenter owns the selection and the first visible index, `Top`. Up and Down move one item. PgUp and PgDn shift both indices by the visible list height. Clamp the selection to the available items and `Top` to the range from zero to the item count minus the visible rows, with zero as the floor. Adjust `Top` to keep the selection visible. Fit the viewport before painting and use the same `Top` for the rows and scrollbar. When a catalog covers the Library list, fit a copy for the background so the saved position survives until the list resumes.

Use `ui.InsetDialogPane` with `ui.VerticalScrollbar` to place the track on the right border beside the list rows. Leave the border plain when all items fit. The frame uses the same colors and single-cell fallback as Translation. Library catalog results use the same right border for books, names and groups. Keep the one-cell right margin inside the frame and calculate the scrollbar from the displayed results and their fitted `Top`. The book dialogs reserve one cell of padding on each side and one list row for a diagnostic when present. Chapters and Bookmarks fit the theme padding around the list, reserve a prompt row, and show the preview when space permits. While editing the search pattern, paging leaves the selection and query intact.

Use `ui.VerticalViewport` for direction indicators on every vertically scrollable dialog. Show ↓ when there are rows below, ↑ when there are rows above, and ↑↓ when both directions are available. Hide the indicators when all rows fit. Use the actual viewport bounds, since the thumb can fill a one-row track. Reserve the right end of the bottom border for the indicators. Chapters and Bookmarks use the right end of their search and message row. Use ^ and v when the terminal counts arrows as wide. Recalculate after scrolling and resizing.

Check the frame and page movement in a pseudo-terminal at 80×24 and 8×7. With default padding the book lists have 14 and 3 rows respectively. Chapters and Bookmarks have 3 rows with the preview at 80×24 and 1 row with extra space above the prompt at 8×7. Verify that the thumb stays beside the rows after a resize and that an ambiguous-width glyph uses its ASCII fallback in East Asian width mode.

## File and folder picker

[Filepicker](internal/tui/filepicker) provides a terminal-independent `FilePickerPresenter[T]` and a gocui `FilePickerView[T]`. Each host owns an instance and supplies its pane, launch directory and actions. The presenter owns the listing, selection, viewport, diagnostic and scroll lifetime. A successful browse preserves the path through a link. An unsuccessful read keeps the last successful listing. Enter descends into a directory or passes the original file path to the host. Esc invokes the host's cancel action.

For Files, call `filepicker.New(start)` and pass the result as `Picker` to a `FilePickerView[struct{}]`. Set `Pane` and supply `Actions` with `LaunchDir`, `OpenFile` and `Cancel`. The host can keep the picker open after accepting a file. An error returned by the host appears below the list. Use `Policy[T].File` to filter regular files and attach host data, `Compare` to order them, and `Label` on the view to provide a label and fixed suffix.

For Folders only, call `picker.Open(start, filepicker.Policy[struct{}]{FoldersOnly: true})` on a fresh `FilePickerPresenter[struct{}]`. Supply `Actions.ChooseDirectory` and set `Current` on the view to `&filepicker.DirectoryBinding{Key: 's', Hint: "Select", ShortHint: "Use"}`. The action receives the open directory even when a child is highlighted. The host chooses the key. The picker reserves `c` for the launch directory and `h` for home. A collision fails before any bindings are installed. Both examples use `view.Bind` to install bindings and `view.Draw` to render. Hosts with their own dispatch can use `BindNavigation` and forward actions to `picker.Input`. Forward the route lifecycle to the presenter so suspending pauses the selected label and exiting stops its timer.

[File System](internal/tui/bookdialog) supplies book metadata, order, labels and format suffixes. Its current-directory binding is `a` for registration. The app owns book opening, preference persistence, focus and navigation. [The terminal tests](internal/tui/filepicker_realgui_linux_test.go) exercise both generic hosts with their own panes.

Both hosts enable uppercase `A` through `FilePickerView.NewDirectory` and supply `Actions.NewDirectory` to open a child route. The picker checks for a shortcut collision before installing bindings. The [directory prompt](internal/tui/filepicker/new_directory.go) owns the draft and caret. It uses the parent path captured when the prompt opened. A successful single-directory creation refreshes the listing and selects the child. A failed refresh keeps the previous listing and reports the failure on the picker.

The stack suspends the picker, pauses label scrolling and fits a copy of the covered viewport. The prompt handles editing and confirmation until it closes. It uses the shared notice for errors and a compact message in the frame when the notice is too wide. Export enables the action during idle folder selection. The metadata editor inserts `A` as text.

## Favorite directories

File System and export Folders enable `filepicker.Policy.Favorites` and supply favorite actions. Successful listings put the current directory and its parent ahead of sorted children. The parent is initially selected when present. The picker passes the highlighted path to the save action and its own browse operation to the Favorites route. File System registration and export confirmation use the open directory.

The [Favorites presenter](internal/tui/favorites/presenter.go) owns selection, scroll and full-path search. Opening the list suspends the picker. Its removal question captures a path and accepts only confirmation or cancellation. Covered views fit copies of their viewports. The stack restores focus and bindings before processing the next key. Directory labels use a display conversion that leaves the path used for storage and navigation intact.

The [reading journal](internal/history/favorites.go) records favorite additions and removals independently of books. It cleans absolute paths without resolving symlinks. Addition checks for duplicates under the journal lock. Compaction retains active favorites alongside the existing history and preferences.

The terminal owns one [notice](internal/tui/ui/notice.go) for clipboard and picker messages. It measures the complete panel in cells, hides it while space is insufficient and reports visible bounds for clipping native illustrations. Each display uses one clock for scheduling and expiry. Its UI-thread callbacks check that the same animation is still active before fading or rescheduling. Route changes and the transition from export Folders to the form dismiss it.

## Library export

Book actions captures the entry and source while the catalog owns the query and viewport. Choosing Export replaces Book actions with an export route above the same catalog. [ExportPresenter](internal/tui/exportui/presenter.go) owns the menu, folder picker and draft. Its view draws a single active pane. The covered catalog fits a copy of the viewport and keeps the editor callback for queued input after Esc.

The selected source opens the captured entry with `OpenWithLocation`. Its returned file or volume identifies the protected source. The draft combines catalog metadata with missing fields from the full book. The [exporter contract](internal/bookexport/export.go) supplies the descriptor, metadata fields and writer. FB2.ZIP wraps the FB2 writer. EPUB and MOBI share HTML rendering and generate navigation from chapter headings when the source has no table of contents.

The [save operation](internal/bookexport/save.go) checks the source and destination, writes a private temporary file, closes it and publishes it in the chosen directory. A replacement requires confirmation and a second check of the target identity. Cancellation and publication share a lock. A successful publication updates the session folder even when resize dismisses the route before the UI completion. AppPresenter waits for write cleanup on shutdown. The export path opens no reader session.

## Internal links and reading history

The [reader](internal/tui/reader/links.go) records linked runs while assembling source lines. Adjacent runs sharing a destination form one occurrence. Block and inline targets retain the source rows of their enclosing block, so a note excerpt ends before the next note. Inline anchors also keep their start within the first row. The reader projects the logical byte ranges through the same mappings as speech to find the visible occurrences on both pages.

Each occurrence has a logical source range. The reader projects its visible fragments through page geometry, alignment and clipping. The same ranges drive the underline, selected background and tooltip anchor. The [link view](internal/tui/links/view.go) places the counter and excerpt below the last visible row when space permits. It can place the tooltip above or beside the label. The page retains its normal colors and late native image draws wait until the reader returns.

The [link presenter](internal/tui/links/presenter.go) owns the active choice and diagnostic. On dismissal or follow, the reader remembers the occurrence. A committed page change or book replacement clears that memory. Reflow recalculates the visible choices and keeps the selected or remembered range only while visible. A search preview leaves the committed position intact. Link selection stays in memory for the session.

The application routes Tab and Shift+Tab to phrase navigation during active narration, including pause and phrase selection. Otherwise these keys cycle through links on the visible spread. Enter follows a selected link. Esc, q and plain arrows restore the reader without moving. For other reading shortcuts, the [route bindings](internal/tui/routes.go) restore reader focus before invoking its registered handler once. The next queued event reaches the resulting route.

The [application presenter](internal/tui/reading_history.go) records successful link and chapter jumps using the committed position, including the row discriminator. It resolves the destination against the current pagination and saves through the ordinary reading path before changing either stack. Back and Forward record the actual position being left. A new jump clears Forward. Book replacement and shutdown clear both stacks. The journal stores the current reading position as before.

## Search the current book

The reader opens [Book search](internal/tui/book_search.go) as a child route. The application presenter stops narration before the transition. The search view takes focus on the bottom row and uses the progress row for the title and shortcuts. The reader draws the preview page and its illustrations using the selected source range. Its committed position stays available for reflow and cancellation.

The [search presenter](internal/tui/booksearch/presenter.go) captures the original reading position. One worker builds the [clipboard source](internal/tui/reader/search.go) from immutable source lines and reuses it across edits. Each query change cancels the previous scan and replaces any pending request. The worker scans with a case-insensitive Go regular expression and posts its result to the UI queue. The callback checks cancellation before applying it. Exiting cancels the scan and closes the request channel.

During editing the reader displays the first occurrence while the query keeps focus. The first Enter opens the chapter and excerpt when the current scan finishes. The [match index](internal/tui/booksearch/matches.go) stores gaps and lengths in small blocks. The reader looks up ranges intersecting each page and draws the current match in reverse video with a muted background on other occurrences. On reflow it resolves the selected range again, including its row discriminator, and projects the highlights alongside inline styles and bookmarks. The second Enter saves the position through the ordinary jump path. A failed write keeps the preview available for retry.

When a submission opens a preview, the application presenter retains the query, immutable source and match index until book replacement or shutdown. The reader’s `n` and `N` shortcuts create a fresh search route and use the index to find the first or last occurrence on the visible pages. The search presenter resolves starts against the current pagination and wraps when needed. The view reserves room for the chapter and then the right-aligned result number, shortening hints first.

## Bookmarks

The reader maps the same source boundaries used for clipboard text to UTF-8 byte ranges. It indexes source rows on demand, retaining the original spaces and tabs that can share a logical reading offset. Wrapped rows project the ranges through the same display mappings as selection. Reflow recalculates the start page and preserves the selected passage.

The history session records one add or delete event per operation. An add replaces all intersecting ranges for that book. Compaction retains each range’s latest operation, including removals caused by replacement. On open, the reader checks both endpoints against the current source text and skips unusable ranges.

The Bookmarks presenter owns list selection and query state. Its view shares list geometry and drawing with Chapters. The application presenter connects the current session to the reader’s normal jump path. Help suspends the list and restores its focus on return.

The deletion question is a child route of Bookmarks. Its presenter holds the selected source range and passage label. Its view takes focus and binds lowercase `y` to confirm and lowercase `n` or `Esc` to cancel. The list fits a copy of its viewport behind the question. On return, the list editor still targets the live presenter, so a queued search can start immediately. The application presenter resolves the captured range against the current book and removes the highlight and list entry only after the session records the deletion. A failed write returns to the list with a retry message.

## State, background work, and errors

Suspending a screen preserves the state needed to return to it. Background search and playback follow the lifetime of the Presenter that owns them. Deliver worker completions on the UI event loop. Guard against stale completions and cancel or detach route-owned work on permanent exit. A search or sort result can update its owning suspended tab without changing the active route.

When a book opens successfully, navigation returns to the reader. A failed open leaves the current route active and displays the diagnostic. When saving a chapter position fails, Chapters stays active, displays the error, and preserves the reader position. A resize dismisses screens that no longer fit and restores the surviving route’s focus and bindings through the stack.

Preserve compatibility with existing CLI options, shortcuts, and saved data formats. Keep reading position as a logical text offset across reflow. See [the glossary](GLOSSARY.md) for domain terms and persistence semantics.

## Verification

For book imports, test the applicable paths through `bookfile.Open` and `bookfile.OpenLocation`, including ZIP and 7z members selected through INPX. Trace size checks from the archive directory through decompression and buffering to the format decoder. For each limit, verify the boundary and the first rejected size. Check declared sizes before allocation and bound actual reads even when metadata is inaccurate. Verify that errors identify the volume and member. See [TestMOBIArchiveSize](internal/library/inpx_mobi_test.go) for an oversized member test that uses a small fixture.

Run the full suite with `go test ./...`. Exercise Presenter behavior and stack transitions without a terminal, and use pseudo-terminal integration tests for rendering, focus, and keybinding handoff. Cover nested return, tab state restoration, resize, and failure paths when changing the routes involved.

Start independent terminal tests with `startRealGUILoop` or, for a synchronous test, [`runTerminalLoop`](internal/tui/tui.go). Both use the application's Escape decoding. When testing input handoff, send Esc and the next key in the same batch.

For asynchronous tests, control the event that changes the UI. [Search tests](internal/tui/book_search_test.go) hold completions for individual drafts and check the submitted query with the canceled callback applied first or last. [Notice tests](internal/tui/copy_notice_realgui_linux_test.go) advance a per-notice [clock](internal/tui/ui/uitest/clock.go) on the UI thread and wait for a frame after the posted updates. Keep a real timeout to diagnose a stalled event loop.

For changes to Unicode dialog titles or frame widths, check the rendered terminal alongside the gocui cell buffer. In an 80×24 tmux pane, launch Ader with `-dir` pointing to each of two temporary directories named `$'Cafe\u0301'` and `$'Cafe\u0301\u0338'`. Open File System with `f` and inspect `tmux capture-pane -pN`. The top-right corner must occupy column 80 in both cases. Verify that the displayed title fits and that a book opens from the original directory. See [the File System title test](internal/tui/book_destinations_realgui_linux_test.go) for the corresponding buffer checks.

For rows with fixed columns, check the rendered terminal and inspect the painted gocui cells at a narrow width. Use a label with a composable accent and a remaining combining mark, such as `A\u0301\u0338BC`. A string width calculation can miss cells occupied by combining marks. Verify both margins and the exact positions of fixed columns before selection, after selection and during horizontal scrolling. For file rows, also verify that Enter opens the original path. See [`TestFilesPickerUnicodeSuffixRealGUI`](internal/tui/filepicker_realgui_linux_test.go) for an eight-cell row with a fixed `TXT` suffix.

For a dialog that wraps and scrolls text, exercise the minimum supported geometry in a pseudo-terminal. Cover a word exactly as wide as the content area, a word wider than the area, and East Asian width mode when the frame uses ambiguous-width glyphs. Check the painted frame, padding, and scrollbar as applicable, and verify that scrolling reaches the final row. Follow the [Translation pseudo-terminal tests](internal/tui/translation_realgui_linux_test.go) for examples.

For cancelable desktop handoffs, exercise the launcher and its child process through the pseudo-terminal. Verify that cancellation before handoff prevents the external action and that the desktop owns the launched application after handoff. When selection changes cancel pending work, also verify that an input which leaves the anchor and caret in place preserves the request. See the [desktop launcher tests](internal/tui/browser_opener_realgui_linux_test.go) and [browser translation tests](internal/tui/browser_translation_realgui_linux_test.go).

### Editable terminal forms

Exercise each changed form in a pseudo-terminal before handing it off for review. Use the [library export tests](internal/tui/export_realgui_linux_test.go) as examples.

- **Layout and errors.** Resize from 80×24 to the form's minimum size and to the same width with one extra row. For library export these sizes are 24×16 and 24×17. Check the read-only Folder row above File, the 75-column cap and the focused field background. At 23×16 and 24×15 check that the resize notice hides the caret and blocks edits and saves until the form fits again. The catalog and format menu still fit at 12×7. Trigger a validation error at both sizes. Check the painted diagnostic, focus and field values, then correct the input and retry.
- **Caret and editing.** Type a wide character and a combining sequence such as `漢e\u0301`. Move the caret, delete a grapheme and scroll a long value horizontally. Repeat with `RUNEWIDTH_EASTASIAN=1` set before starting the test process. Check the edited text and the caret's terminal cell against the visible field bounds, including the space used by the ellipsis.
- **Focus after dismissal.** Wait for the child dialog to appear. Send its dismissal key and a printable character in the same input batch. Check that the restored field receives the character exactly once. In the export replacement prompt, `nx` declines replacement and inserts `x` into the previously focused field. The existing file must stay unchanged.
- **Automatic suffixes.** Type through a complete suffix into a longer stem, one character at a time. In the FB2 form, appending `.zipper` to `Story` must produce `Story.zipper.fb2`. Also check a complete trailing suffix such as `.fb2.zip` and letters bound to shortcuts in other dialogs. Verify that only the selected extension is appended and the editable stem remains intact.

Run the focused export examples on Linux from the Ader root.

```bash
export TMPDIR=/var/tmp GOTMPDIR=/var/tmp
go test ./internal/tui -count=1 -run '^TestExport(Editor|CompactErrors|EastAsianCaret|Filename|ReplaceBatch|Esc)RealGUI$'
```
