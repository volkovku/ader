# Library loading indicator

## 1. Context and locked assumptions

Opening a registered directory library starts building its index immediately, without a query and without blocking the GUI. Display an animated `Loading` line in the center of the results pane until indexing finishes. This supersedes the lazy-first-query behavior of [Library screen](library-screen.md) for the TUI only. Directory and INPX libraries use the same flow.

[INPX loading progress](library-loading-progress.md) extends the spinner with a theme-accent sweep and separate percentages for reading the INPX catalog and building its search index. Its progress and rendering rules supersede the loading indicator details below.

## 2. Go package layout and contracts

Module `ader`, package `ader/internal/tui`. Keep the existing `libraryScreenSource` and `library.Library` contracts unchanged. Pass the new screen's concrete `directory.Reindex` method as the indexing operation. Its existing errors pass through unchanged; no new public APIs, errors, or keybindings.

Add to `internal/tui/library_screen.go`:

```go
const (
    libraryLoadingFrames   = "|/-\\"
    libraryLoadingInterval = 120 * time.Millisecond
)

type libraryLoading struct {
    cancel context.CancelFunc
    timer  *time.Timer
    frame  int
}

// Add to libraryScreen.
// loading *libraryLoading
// indexErr error

func (s *libraryScreen) startIndex(reindex func(context.Context) error, enqueue func(func()))
func (s *libraryScreen) scheduleLoadingFrame(ctx context.Context, loading *libraryLoading, enqueue func(func()))
func (s *libraryScreen) cancelIndex()
```

The `reindex` and `enqueue` callbacks are non-nil; `enqueue` must dispatch callbacks to the thread that owns the screen (use existing `libraryEnqueue` for a real GUI). Call `startIndex` once per newly opened GUI screen. The existing nil-GUI path models navigation without starting background work. Keep `drawLibraryResults`, `scheduleSearch`, `openLibraryScreen`, `closeLibraryScreen`, and `Run` signatures unchanged. Tests belong in `internal/tui/library_loading_test.go`.

## 3. Execution logic and invariants

1. Keep the existing library selection, minimum-size and focus rules. After successfully creating a fresh directory and passing the size check, set up the screen with empty query/results in All mode. For a real GUI, mark the screen loading and launch `Directory.Reindex` off the GUI thread before drawing the initial screen. If initial drawing fails, cancel indexing and clear the screen. Invalid selection, construction failure, and too-small terminals do not start an index operation.
2. Start indexing with a new cancellable context and frame zero (`|`). Start a one-shot 120 ms timer. Its callback enqueues a frame advance, which only applies if the same load is still active; increment modulo the number of frames and rearm the timer on the GUI thread. Do not start another timer until the tick callback is applied. Indexing and the timer may enqueue independently, but only the owning thread mutates screen state or views. Asynchronous work skips enqueue when it observes cancellation; every enqueued callback rechecks load identity before changing state.
3. While loading, draw only the spinner line in the results pane content. The nine ASCII cells form a single line (`| Loading`, `/ Loading`, `- Loading`, `\ Loading`); use the normal pane colors. For an interior of `columns` by `rows`, the leading column is `(columns - 9) / 2` and the row is `(rows - 1) / 2` (zero-based, rounding up/left on ties). All supported interiors fit the line; calculate offsets anew on every draw from the view's size. Keep both pane frames, tabs and the query cursor as before. Query edits and mode changes update their visible values but do not start searches or restart indexing. Up, Down, and Enter have no selectable results to act on.
4. On the active completion callback, stop the animation, cancel the index context and clear the active load. On success use the existing `scheduleSearch` on the latest query and mode. A blank or whitespace-only query does not search and leaves the pane blank. A nonblank query is debounced normally and uses the already built snapshot; only then may `Searching…` appear. Do not impose a minimum spinner dwell time. Later queries and author/series group lookups keep their current behavior. INPX warnings still appear with successful search results.
5. On indexing error, show the error via the existing results-pane error formatting in place of `Loading`. Do not search even if the user enters or edits a nonblank query or changes tabs; preserve the error until exit. `Esc` then Enter on the library starts a fresh attempt. Ordinary search errors and their retry behavior do not change.
6. Esc, resize below the library minimum, and reader exit cancel indexing and pending search work. Closing the screen retains the existing book-dialog tab, selection and scroll rules; resize can still close the book dialog under its own minimum. No queued frame or completion from a canceled screen can update it, start a search, or affect a reopened screen.

## 4. Behavior scenarios

| ID | Given | When | Then |
| --- | --- | --- | --- |
| TC-01 | A fresh screen with an empty query and a blocked index operation | Start indexing and draw, then apply queued frame callbacks and redraw using representative odd/even interiors including the minimum | The operation starts before input, one centered `Loading` line is visible with the initial frame, successive frames wrap in order, and the centering uses the new interior on resize. |
| TC-02 | Indexing is blocked and search methods capture their calls | Edit the query several times and change modes while indexing; release the operation successfully and apply its callbacks | Search does not run during indexing. Only the latest nonblank query in the final mode is searched after success, with the ordinary search pending state and resulting data. |
| TC-03 | A screen indexing without a nonblank query | Complete successfully with an empty or whitespace-only query | The animation disappears, the pane is blank, and no search is started. |
| TC-04 | Indexing fails with an identifiable error while a query is present | Apply completion, edit or change mode, and start a fresh screen after Esc | The pane shows the index error without `Loading`, edits cannot hide the error or dispatch search, and a fresh screen starts a new attempt. |
| TC-05 | Indexing has queued a tick, with either the operation still blocked or its success also queued | Press Esc, open a fresh screen, then apply the old callbacks | The old operation's context is canceled, registry selection and origin survive, and old callbacks cannot render a frame, start a search, or affect the new screen. |

For terminal verification, use a temporary registered fixture whose index takes long enough for at least two frames. Open it with a blank query, inspect both coordinates relative to the results border, resize while loading, and verify the spinner stops on success and Esc. Verify closing on too-small resize and quitting while loading. Do not index the user's library for verification.

## 5. Out of scope

Index persistence, manual refresh, percentages, library API changes, changes to search behavior after the initial index, and book reader layout changes.
