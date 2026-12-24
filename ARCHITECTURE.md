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
| [`bookdialog`](internal/tui/bookdialog) | The Recent books, File System, and Library dialogs and their shared list rendering |
| [`navigationmenu`](internal/tui/navigationmenu) | The reader’s Navigation modal and destination selection |
| [`libraryui`](internal/tui/libraryui) | The All, Title, Authors, and Series search tabs, groups, registration, sorting, and book actions |
| [`chapters`](internal/tui/chapters) | Chapter list, search, preview, and selection |
| [`themepicker`](internal/tui/themepicker) | Theme preview and confirmation |
| [`help`](internal/tui/help) | Context-sensitive shortcut help |
| [`narration`](internal/tui/narration) | Playback, phrase navigation, and synthesis or download prompts |
| [`translation`](internal/tui/translation) | Selected-text translation, request lifecycle, and result scrolling |
| [`navigation`](internal/tui/navigation) | The terminal-independent route stack and lifecycle contracts |
| [`ui`](internal/tui/ui) | Shared terminal components, styles, and binding helpers |

## Navigation and lifecycle

One [navigation stack](internal/tui/navigation/stack.go) owns the active route. Feature actions and automatic events such as resize or narration prompt changes drive explicit stack transitions. The stack starts with the reader.

| Transition | Presenter lifecycle | View lifecycle |
| --- | --- | --- |
| `Push` opens a child screen or modal | Suspend the parent and enter the child | Deactivate the parent, then activate the child |
| `Switch` selects a sibling tab on the same level | Suspend the old tab and enter or resume the selected tab | Deactivate the old tab, then activate the selected tab |
| `Pop` goes back one screen level | Exit the popped routes and resume the parent | Deactivate the child, then reactivate the parent |
| `Close` shuts down navigation | Exit all remaining routes | Deactivate the active View |

An active View installs its bindings and takes focus. Deactivation removes its bindings. The handoff happens within the transition, so the next key in the same terminal event batch reaches the newly active route.

The reader opens the navigation menu with `o` or `Esc`. The reader and menu share the destination shortcuts `c`, `r`, `f`, and `L`. The application presenter stops narration when the menu or a direct destination opens and removes the menu before opening the selected destination. Chapters, Recent books, File System, and Library are separate child routes of the reader.

`Esc` restores the parent route’s interaction state and focus. From Library, a catalog opens as a child route, and the catalog can open an author or series group. Closing the group restores the catalog query, selection, vertical scroll, and focus. Closing the catalog restores the selected library and list scroll. Switching catalog tabs preserves each tab’s state at the same stack level.

## State, background work, and errors

Suspending a screen preserves the state needed to return to it. Background search and playback follow the lifetime of the Presenter that owns them. Deliver worker completions on the UI event loop. Guard against stale completions and cancel or detach route-owned work on permanent exit. A search or sort result can update its owning suspended tab without changing the active route.

When a book opens successfully, navigation returns to the reader. A failed open leaves the current route active and displays the diagnostic. When saving a chapter position fails, Chapters stays active, displays the error, and preserves the reader position. A resize dismisses screens that no longer fit and restores the surviving route’s focus and bindings through the stack.

Preserve compatibility with existing CLI options, shortcuts, and saved data formats. Keep reading position as a logical text offset across reflow. See [the glossary](GLOSSARY.md) for domain terms and persistence semantics.

## Verification

Run the full suite with `go test ./...`. Exercise Presenter behavior and stack transitions without a terminal, and use pseudo-terminal integration tests for rendering, focus, and keybinding handoff. Cover nested return, tab state restoration, resize, and failure paths when changing the routes involved.

For changes to Unicode dialog titles or frame widths, check the rendered terminal alongside the gocui cell buffer. In an 80×24 tmux pane, launch Ader with `-dir` pointing to each of two temporary directories named `$'Cafe\u0301'` and `$'Cafe\u0301\u0338'`. Open File System with `f` and inspect `tmux capture-pane -pN`. The top-right corner must occupy column 80 in both cases. Verify that the displayed title fits and that a book opens from the original directory. See [the File System title test](internal/tui/book_destinations_realgui_linux_test.go) for the corresponding buffer checks.

For a dialog that wraps and scrolls text, exercise the minimum supported geometry in a pseudo-terminal. Cover a word exactly as wide as the content area, a word wider than the area, and East Asian width mode when the frame uses ambiguous-width glyphs. Check the painted frame, padding, and scrollbar as applicable, and verify that scrolling reaches the final row. Follow the [Translation pseudo-terminal tests](internal/tui/translation_realgui_linux_test.go) for examples.

For cancelable desktop handoffs, exercise the launcher and its child process through the pseudo-terminal. Verify that cancellation before handoff prevents the external action and that the desktop owns the launched application after handoff. When selection changes cancel pending work, also verify that an input which leaves the anchor and caret in place preserves the request. See the [desktop launcher tests](internal/tui/browser_opener_realgui_linux_test.go) and [browser translation tests](internal/tui/browser_translation_realgui_linux_test.go).
