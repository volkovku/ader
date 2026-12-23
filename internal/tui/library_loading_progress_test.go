package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"ader/internal/library"

	"github.com/jroimartin/gocui"
)

const testLoadingAccent = gocui.Attribute(42)

func libraryLoadingCells(text string) int {
	return len([]rune(text))
}

func wantLibraryLoadingLabel(columns int, progress library.IndexProgress) string {
	fits := func(label string) bool {
		return 1+1+libraryLoadingCells(label) <= columns
	}
	switch progress.Stage {
	case library.IndexReadingINPX:
		full := fmt.Sprintf("Reading INPX %d%%", progress.Percent)
		if fits(full) {
			return full
		}
		medium := fmt.Sprintf("Read %d%%", progress.Percent)
		if fits(medium) {
			return medium
		}
		return fmt.Sprintf("Read%d%%", progress.Percent)
	case library.IndexBuilding:
		full := fmt.Sprintf("Indexing %d%%", progress.Percent)
		if fits(full) {
			return full
		}
		medium := fmt.Sprintf("Index %d%%", progress.Percent)
		if fits(medium) {
			return medium
		}
		return fmt.Sprintf("Idx %d%%", progress.Percent)
	default:
		return "Loading"
	}
}

type loadingLineStyle struct {
	visible           string
	fg                []int
	backgroundChanged bool
	finalFg           int
}

func parseLoadingLineStyle(t *testing.T, text string) loadingLineStyle {
	t.Helper()
	runes := []rune(text)
	var visible strings.Builder
	var fg []int
	current := -1
	backgroundChanged := false
	for index := 0; index < len(runes); {
		if runes[index] != '\x1b' {
			visible.WriteRune(runes[index])
			fg = append(fg, current)
			index++
			continue
		}
		if index+1 >= len(runes) || runes[index+1] != '[' {
			t.Fatalf("unsupported escape in loading line %q", text)
		}
		end := index + 2
		for end < len(runes) && (runes[end] == ';' || (runes[end] >= '0' && runes[end] <= '9')) {
			end++
		}
		if end >= len(runes) || runes[end] != 'm' {
			t.Fatalf("unsupported escape in loading line %q", text)
		}
		params := strings.Split(string(runes[index+2:end]), ";")
		for paramIndex := 0; paramIndex < len(params); {
			param := params[paramIndex]
			switch {
			case param == "" || param == "0" || param == "39":
				current = -1
				paramIndex++
			case param == "38":
				if paramIndex+2 >= len(params) || params[paramIndex+1] != "5" {
					t.Fatalf("unsupported foreground escape %q in %q", params, text)
				}
				value, err := strconv.Atoi(params[paramIndex+2])
				if err != nil {
					t.Fatalf("invalid foreground value in %q: %v", text, err)
				}
				current = value
				paramIndex += 3
			case param == "48" || param == "49":
				backgroundChanged = true
				if param == "48" && paramIndex+2 < len(params) && params[paramIndex+1] == "5" {
					paramIndex += 3
				} else {
					paramIndex++
				}
			default:
				t.Fatalf("unexpected SGR parameter %q in %q", param, text)
			}
		}
		index = end + 1
	}
	return loadingLineStyle{
		visible:           visible.String(),
		fg:                fg,
		backgroundChanged: backgroundChanged,
		finalFg:           current,
	}
}

func checkLibraryLoadingLine(t *testing.T, columns, frame int, sweep uint64, progress library.IndexProgress, accent gocui.Attribute) loadingLineStyle {
	t.Helper()
	text, cells := LibraryLoadingLine(columns, frame, sweep, progress, accent)
	frames := []rune(LibraryLoadingFrames)
	wantVisible := string(frames[frame%len(frames)]) + " " + wantLibraryLoadingLabel(columns, progress)
	style := parseLoadingLineStyle(t, text)
	if style.visible != wantVisible {
		t.Fatalf("libraryLoadingLine(%d, %d, %d, %+v) visible = %q, want %q", columns, frame, sweep, progress, style.visible, wantVisible)
	}
	if wantCells := libraryLoadingCells(style.visible); cells != wantCells {
		t.Errorf("libraryLoadingLine(%d, %d, %d, %+v) cells = %d, want visible width %d", columns, frame, sweep, progress, cells, wantCells)
	}
	if cells > columns {
		t.Errorf("libraryLoadingLine(%d, %d, %d, %+v) cells = %d, want fit within columns", columns, frame, sweep, progress, cells)
	}
	if style.backgroundChanged {
		t.Errorf("libraryLoadingLine(%d, %d, %d, %+v) changed background in %q, want unchanged", columns, frame, sweep, progress, text)
	}
	if style.finalFg != -1 {
		t.Errorf("libraryLoadingLine(%d, %d, %d, %+v) leaked foreground %d at end of %q", columns, frame, sweep, progress, style.finalFg, text)
	}
	return style
}

func assertLibraryProgressFrame(t *testing.T, g *gocui.Gui, theme Theme, screen *LibrarySearchPresenter, columns, rows int, progress library.IndexProgress, label string) {
	t.Helper()
	if screen.Loading == nil {
		t.Fatalf("%s: screen has no active loading state", label)
	}
	lines := drawLibraryResultsLines(t, g, theme, screen, columns, rows)
	frames := []rune(LibraryLoadingFrames)
	glyph := frames[screen.Loading.Frame%len(frames)]
	wantLine := string(glyph) + " " + wantLibraryLoadingLabel(columns, progress)
	wantColumn := max(0, (columns-libraryLoadingCells(wantLine))/2)
	wantRow := max(0, (rows-1)/2)
	for row, line := range lines {
		if row == wantRow {
			want := strings.Repeat(" ", wantColumn) + wantLine
			if got := strings.TrimRight(line, " "); got != want {
				t.Errorf("%s: interior %dx%d row %d = %q, want %q at column %d", label, columns, rows, row, got, want, wantColumn)
			}
			continue
		}
		if strings.TrimSpace(line) != "" {
			t.Errorf("%s: interior %dx%d unexpected nonblank row %d = %q, want only loading line at row %d", label, columns, rows, row, line, wantRow)
		}
	}
	if len(lines) <= wantRow {
		t.Errorf("%s: interior %dx%d rendered %d rows, want loading line at row %d", label, columns, rows, len(lines), wantRow)
	}
	for row := rows; row < len(lines); row++ {
		if strings.TrimSpace(lines[row]) != "" {
			t.Errorf("%s: interior %dx%d nonblank row %d beyond interior: %q", label, columns, rows, row, lines[row])
		}
	}
}

type progressScreenDriver struct {
	report  func(library.IndexProgress)
	updates chan library.IndexProgress
	acked   chan struct{}
}

func startProgressDriver(t *testing.T, screen *LibrarySearchPresenter, enqueue func(func())) *progressScreenDriver {
	t.Helper()
	reports := make(chan func(library.IndexProgress), 1)
	updates := make(chan library.IndexProgress)
	acked := make(chan struct{}, 1)
	reindex := func(ctx context.Context, report func(library.IndexProgress)) error {
		reports <- report
		for {
			select {
			case progress := <-updates:
				report(progress)
				acked <- struct{}{}
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	screen.StartIndex(reindex, enqueue)
	t.Cleanup(screen.CancelIndex)
	report := receiveLibraryScreenEvent(t, reports)
	if report == nil {
		t.Fatal("startIndex passed nil progress callback")
	}
	return &progressScreenDriver{report: report, updates: updates, acked: acked}
}

func (driver *progressScreenDriver) send(t *testing.T, progress library.IndexProgress) {
	t.Helper()
	select {
	case driver.updates <- progress:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out sending worker progress")
	}
	select {
	case <-driver.acked:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for worker progress acknowledgement")
	}
}

func TestTC09_LibraryLoadingProgressRenderingAndSweep(t *testing.T) {
	cases := []struct {
		name     string
		columns  int
		frame    int
		progress library.IndexProgress
		want     string
	}{
		{name: "ordinary spacious", columns: 40, frame: 0, progress: library.IndexProgress{}, want: "Loading"},
		{name: "ordinary minimum", columns: 10, frame: 1, progress: library.IndexProgress{}, want: "Loading"},
		{name: "ordinary zero stage ignores percent", columns: 40, frame: 2, progress: library.IndexProgress{Percent: 55}, want: "Loading"},
		{name: "reading zero spacious", columns: 40, frame: 0, progress: library.IndexProgress{Stage: library.IndexReadingINPX}, want: "Reading INPX 0%"},
		{name: "reading zero minimum", columns: 10, frame: 1, progress: library.IndexProgress{Stage: library.IndexReadingINPX}, want: "Read 0%"},
		{name: "reading full exact fit", columns: 18, frame: 1, progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 42}, want: "Reading INPX 42%"},
		{name: "reading medium fallback", columns: 17, frame: 2, progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 42}, want: "Read 42%"},
		{name: "reading 100 full", columns: 19, frame: 0, progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 100}, want: "Reading INPX 100%"},
		{name: "reading 100 medium", columns: 18, frame: 3, progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 100}, want: "Read 100%"},
		{name: "reading 100 medium minimum fit", columns: 11, frame: 1, progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 100}, want: "Read 100%"},
		{name: "reading 100 no-space minimum", columns: 10, frame: 2, progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 100}, want: "Read100%"},
		{name: "reading 99 minimum", columns: 10, frame: 3, progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 99}, want: "Read 99%"},
		{name: "reading one digit full", columns: 17, frame: 0, progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 9}, want: "Reading INPX 9%"},
		{name: "reading one digit fallback", columns: 16, frame: 1, progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 9}, want: "Read 9%"},
		{name: "building spacious", columns: 40, frame: 0, progress: library.IndexProgress{Stage: library.IndexBuilding}, want: "Indexing 0%"},
		{name: "building 0 full exact fit", columns: 13, frame: 1, progress: library.IndexProgress{Stage: library.IndexBuilding}, want: "Indexing 0%"},
		{name: "building 0 medium fallback", columns: 12, frame: 2, progress: library.IndexProgress{Stage: library.IndexBuilding}, want: "Index 0%"},
		{name: "building 0 minimum fit", columns: 10, frame: 3, progress: library.IndexProgress{Stage: library.IndexBuilding}, want: "Index 0%"},
		{name: "building 42 full exact fit", columns: 14, frame: 0, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 42}, want: "Indexing 42%"},
		{name: "building 42 medium fallback", columns: 13, frame: 1, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 42}, want: "Index 42%"},
		{name: "building 42 medium exact fit", columns: 11, frame: 2, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 42}, want: "Index 42%"},
		{name: "building 42 compact minimum", columns: 10, frame: 3, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 42}, want: "Idx 42%"},
		{name: "building 99 full exact fit", columns: 14, frame: 0, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 99}, want: "Indexing 99%"},
		{name: "building 99 medium fallback", columns: 13, frame: 1, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 99}, want: "Index 99%"},
		{name: "building 99 medium exact fit", columns: 11, frame: 2, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 99}, want: "Index 99%"},
		{name: "building 99 compact minimum", columns: 10, frame: 3, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 99}, want: "Idx 99%"},
		{name: "building 100 full exact fit", columns: 15, frame: 0, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 100}, want: "Indexing 100%"},
		{name: "building 100 medium fallback", columns: 14, frame: 1, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 100}, want: "Index 100%"},
		{name: "building 100 medium exact fit", columns: 12, frame: 2, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 100}, want: "Index 100%"},
		{name: "building 100 compact at 11", columns: 11, frame: 3, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 100}, want: "Idx 100%"},
		{name: "building 100 minimum", columns: 10, frame: 0, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 100}, want: "Idx 100%"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			style := checkLibraryLoadingLine(t, tc.columns, tc.frame, 0, tc.progress, testLoadingAccent)
			frames := []rune(LibraryLoadingFrames)
			if want := string(frames[tc.frame%len(frames)]) + " " + tc.want; style.visible != want {
				t.Errorf("visible loading line = %q, want %q", style.visible, want)
			}
		})
	}
	for percent := 0; percent <= 100; percent++ {
		progress := library.IndexProgress{Stage: library.IndexReadingINPX, Percent: uint8(percent)}
		style := checkLibraryLoadingLine(t, 10, 0, 0, progress, testLoadingAccent)
		label := strings.TrimPrefix(style.visible, "| ")
		if !strings.HasSuffix(label, fmt.Sprintf("%d%%", percent)) {
			t.Errorf("minimum-width reading label for %d%% = %q, want untruncated percent", percent, label)
		}
		if label != wantLibraryLoadingLabel(10, progress) {
			t.Errorf("minimum-width reading label for %d%% = %q, want %q", percent, label, wantLibraryLoadingLabel(10, progress))
		}
	}
	for percent := 0; percent <= 100; percent++ {
		progress := library.IndexProgress{Stage: library.IndexBuilding, Percent: uint8(percent)}
		style := checkLibraryLoadingLine(t, 10, 0, 0, progress, testLoadingAccent)
		label := strings.TrimPrefix(style.visible, "| ")
		if !strings.HasSuffix(label, fmt.Sprintf("%d%%", percent)) {
			t.Errorf("minimum-width building label for %d%% = %q, want untruncated percent", percent, label)
		}
		if label != wantLibraryLoadingLabel(10, progress) {
			t.Errorf("minimum-width building label for %d%% = %q, want %q", percent, label, wantLibraryLoadingLabel(10, progress))
		}
	}

	for _, tc := range []struct {
		name     string
		columns  int
		progress library.IndexProgress
	}{
		{name: "ordinary", columns: 40, progress: library.IndexProgress{}},
		{name: "reading", columns: 40, progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 42}},
		{name: "reading 100 minimum", columns: 10, progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 100}},
		{name: "building zero", columns: 40, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 0}},
		{name: "building middle", columns: 40, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 42}},
		{name: "building 100", columns: 40, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 100}},
		{name: "building 100 minimum", columns: 10, progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 100}},
	} {
		t.Run("sweep "+tc.name, func(t *testing.T) {
			label := wantLibraryLoadingLabel(tc.columns, tc.progress)
			labelCells := libraryLoadingCells(label)
			sweeps := []uint64{0, 1, 2, uint64(labelCells - 1), uint64(labelCells), uint64(labelCells + 1), uint64(labelCells + 2), uint64(2*(labelCells+1)) + 3}
			for _, sweep := range sweeps {
				style := checkLibraryLoadingLine(t, tc.columns, 0, sweep, tc.progress, testLoadingAccent)
				const prefixCells = 2 // spinner and single separating space
				if len(style.fg) != prefixCells+labelCells {
					t.Fatalf("sweep %d styled cells = %d, want %d for %q", sweep, len(style.fg), prefixCells+labelCells, style.visible)
				}
				for index := 0; index < prefixCells; index++ {
					if style.fg[index] != -1 {
						t.Errorf("sweep %d cell %d (spinner/space) fg = %d, want default footer foreground", sweep, index, style.fg[index])
					}
				}
				start := int(sweep%uint64(labelCells+1)) - 1
				for index := 0; index < labelCells; index++ {
					cell := prefixCells + index
					wantAccent := index >= start && index < start+2
					if wantAccent {
						wantFg := int(testLoadingAccent) - 1
						if style.fg[cell] != wantFg {
							t.Errorf("sweep %d label cell %d fg = %d, want literal focus color %d", sweep, index, style.fg[cell], wantFg)
						}
					} else if style.fg[cell] != -1 {
						t.Errorf("sweep %d non-accent label cell %d fg = %d, want default footer foreground", sweep, index, style.fg[cell])
					}
				}
			}
		})
	}

	log := &libraryScreenCallLog{}
	screen := &LibrarySearchPresenter{Order: LibraryDefaultOrder, Source: libraryLoadingSource(log, nil)}
	enqueue, enqueued := libraryLoadingCallbacks(32)
	driver := startProgressDriver(t, screen, enqueue)
	g := newLibraryScreenGUI(t)
	theme := libraryLoadingTheme()
	interiors := []struct {
		name          string
		columns, rows int
	}{
		{name: "spacious", columns: 40, rows: 7},
		{name: "resized", columns: 22, rows: 4},
		{name: "minimum", columns: 10, rows: 2},
	}
	states := []struct {
		name     string
		progress library.IndexProgress
	}{
		{name: "ordinary", progress: library.IndexProgress{}},
		{name: "reading zero", progress: library.IndexProgress{Stage: library.IndexReadingINPX}},
		{name: "reading middle", progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 42}},
		{name: "reading 100", progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 100}},
		{name: "building zero", progress: library.IndexProgress{Stage: library.IndexBuilding}},
		{name: "building middle", progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 42}},
		{name: "building 100", progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 100}},
	}
	for _, state := range states {
		driver.send(t, state.progress)
		for _, interior := range interiors {
			assertLibraryProgressFrame(t, g, theme, screen, interior.columns, interior.rows, state.progress, state.name+"/"+interior.name)
		}
	}
	view, err := g.View(LibraryResultsView)
	if err != nil {
		t.Fatal(err)
	}
	if view.FgColor != theme.FooterText || view.BgColor != theme.FooterBackground {
		t.Errorf("results view colors = (%d, %d), want footer foreground/background (%d, %d)",
			view.FgColor, view.BgColor, theme.FooterText, theme.FooterBackground)
	}
	if screen.Loading == nil || screen.Loading.Frame != 0 || screen.Loading.Sweep != 0 {
		t.Fatalf("loading before ticks = %+v, want frame 0 and sweep 0", screen.Loading)
	}
	firstTick := receiveLibraryScreenEvent(t, enqueued)
	if firstTick == nil {
		t.Fatal("missing first loading tick")
	}
	firstTick()
	if screen.Loading == nil || screen.Loading.Frame != 1 || screen.Loading.Sweep != 1 {
		t.Fatalf("loading after first tick = %+v, want frame 1 and sweep 1", screen.Loading)
	}
	assertLibraryProgressFrame(t, g, theme, screen, 22, 4, states[len(states)-1].progress, "after first tick")
	secondTick := receiveLibraryScreenEvent(t, enqueued)
	if secondTick == nil {
		t.Fatal("missing second loading tick")
	}
	secondTick()
	if screen.Loading == nil || screen.Loading.Frame != 2 || screen.Loading.Sweep != 2 {
		t.Fatalf("loading after second tick = %+v, want frame 2 and sweep 2", screen.Loading)
	}
	assertLibraryProgressFrame(t, g, theme, screen, 10, 2, states[len(states)-1].progress, "after second tick")
}

func TestTC10_LibraryLoadingProgressMailboxAndReopen(t *testing.T) {
	log := &libraryScreenCallLog{}
	oldScreen := &LibrarySearchPresenter{Order: LibraryDefaultOrder, Source: libraryLoadingSource(log, nil)}
	oldEnqueue, oldEnqueued := libraryLoadingCallbacks(32)
	oldDriver := startProgressDriver(t, oldScreen, oldEnqueue)
	// Hold the initial tick so no frame callback can be confused with progress.
	oldTick := receiveLibraryScreenEvent(t, oldEnqueued)
	if oldTick == nil {
		t.Fatal("missing initial old loading tick")
	}
	theme := libraryLoadingTheme()
	g := newLibraryScreenGUI(t)
	updates := []library.IndexProgress{
		{Stage: library.IndexReadingINPX, Percent: 0},
		{Stage: library.IndexReadingINPX, Percent: 13},
		{Stage: library.IndexReadingINPX, Percent: 67},
		{Stage: library.IndexReadingINPX, Percent: 99},
		{Stage: library.IndexReadingINPX, Percent: 100},
		{Stage: library.IndexBuilding, Percent: 0},
		{Stage: library.IndexBuilding, Percent: 7},
		{Stage: library.IndexBuilding, Percent: 42},
		{Stage: library.IndexBuilding, Percent: 99},
		{Stage: library.IndexBuilding, Percent: 100},
	}
	for _, progress := range updates {
		oldDriver.send(t, progress)
		assertNoLibraryCallback(t, oldEnqueued, fmt.Sprintf("worker progress %+v", progress))
		assertLibraryProgressFrame(t, g, theme, oldScreen, 40, 7, progress, fmt.Sprintf("active worker progress %+v", progress))
	}
	oldText := strings.Join(drawLibraryResultsLines(t, g, theme, oldScreen, 40, 7), "\n")
	if !strings.Contains(oldText, "Indexing 100%") {
		t.Errorf("active building pane = %q, want Indexing 100%%", oldText)
	}
	if oldScreen.Loading == nil {
		t.Fatal("active screen lost loading state")
	}

	libraries := []library.RegistryEntry{
		{Name: "Other", Path: t.TempDir()},
		{Name: "Selected", Path: t.TempDir()},
	}
	position := OpenList{Selected: 1, Top: 0}
	r := AppPresenter{Reader: Reader{Loaded: true},
		bookPath:  "current.fb2",
		bookLabel: "Current Book",

		libraryScreen: oldScreen,
		opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: libraries, LibrariesList: position},
			Active: true,
			Tab:    LibrariesTab,
			Tabs:   []BookTab{FilesTab, LibrariesTab},
		},
	}
	if err := terminalForTest(&r).escapeLibraryScreen(g); err != nil {
		t.Fatal(err)
	}
	if r.libraryScreen != nil || oldScreen.Loading != nil || oldScreen.Pending || oldScreen.Timer != nil || oldScreen.Cancel != nil {
		t.Fatalf("Esc left old screen active: reader=%+v loading=%+v pending=%t timer=%v cancel=%v",
			r.libraryScreen, oldScreen.Loading, oldScreen.Pending, oldScreen.Timer, oldScreen.Cancel)
	}
	if err := terminalForTest(&r).selectBook(nil); err != nil {
		t.Fatal(err)
	}
	fresh := r.libraryScreen
	if fresh == nil || fresh == oldScreen || fresh.Entry != libraries[position.Selected] || fresh.Order != library.BookOrderAuthor {
		t.Fatalf("reopened screen = %+v, want fresh author-order screen for %+v", fresh, libraries[position.Selected])
	}
	freshLog := &libraryScreenCallLog{}
	fresh.Source = libraryLoadingSource(freshLog, nil)
	freshEnqueue, freshEnqueued := libraryLoadingCallbacks(32)
	freshDriver := startProgressDriver(t, fresh, freshEnqueue)
	freshTick := receiveLibraryScreenEvent(t, freshEnqueued)
	if freshTick == nil {
		t.Fatal("missing fresh initial loading tick")
	}
	freshProgress := library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 25}
	freshDriver.send(t, freshProgress)
	assertNoLibraryCallback(t, freshEnqueued, "fresh worker progress")
	freshLoad := fresh.Loading
	if freshLoad == nil || freshLoad.Frame != 0 || freshLoad.Sweep != 0 {
		t.Fatalf("fresh loading before ticks = %+v, want frame 0 sweep 0", freshLoad)
	}
	assertLibraryProgressFrame(t, g, theme, fresh, 40, 7, freshProgress, "fresh screen before stale progress")

	oldDriver.report(library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 88})
	oldDriver.report(library.IndexProgress{Stage: library.IndexBuilding, Percent: 64})
	oldDriver.report(library.IndexProgress{Stage: library.IndexBuilding, Percent: 100})
	assertNoLibraryCallback(t, freshEnqueued, "stale old progress on fresh screen")
	assertNoLibraryCallback(t, oldEnqueued, "stale old progress on old screen")
	if fresh.Loading != freshLoad || freshLoad.Frame != 0 || freshLoad.Sweep != 0 {
		t.Fatalf("stale old progress changed fresh loading = %+v, want same %+v", fresh.Loading, freshLoad)
	}
	assertLibraryProgressFrame(t, g, theme, fresh, 40, 7, freshProgress, "fresh screen after stale progress")
	if oldScreen.Loading != nil {
		t.Fatalf("stale old progress revived old screen loading = %+v", oldScreen.Loading)
	}
	assertBlankLibraryResultsPane(t, newLibraryScreenGUI(t), theme, oldScreen, 40, 7, "old screen after stale progress")
}
