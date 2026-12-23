//go:build linux

package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/library"
	"ader/internal/piper"
	"ader/internal/tui/bookdialog"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
)

const (
	chapterModalRealGUIEnv = "ADER_TUI_CHAPTER_MODAL_REAL_GUI"
	chapterModalCaseEnv    = "ADER_TUI_CHAPTER_MODAL_CASE"

	chapterModalBarrierKey = "\x14"
	chapterModalUp         = "\x1bOA"
	chapterModalDown       = "\x1bOB"
	chapterModalLeft       = "\x1bOD"
	chapterModalRight      = "\x1bOC"
	chapterModalPgUp       = "\x1b[5~"
	chapterModalPgDn       = "\x1b[6~"
	chapterModalTab        = "\t"
	chapterModalBacktab    = "\x1b[Z"
	chapterModalEnter      = "\r"
	chapterModalEsc        = "\x1b"
	chapterModalBackspace  = "\x08"
	chapterModalBackspace2 = "\x7f"

	chapterModalPreviewWait = 1500 * time.Millisecond
)

var chapterModalForbiddenHelp = []string{"switch tab", "launch directory", "browse from"}

type chapterModalBarrier struct {
	count atomic.Int64
}

type chapterModalGUI struct {
	g       *gocui.Gui
	loop    *realGUILoop
	barrier *chapterModalBarrier
	master  *os.File
	cleanup func()
}

func startChapterModalGUI(t *testing.T, r *AppPresenter) *chapterModalGUI {
	t.Helper()
	return startChapterModalTerminal(t, terminalForTest(r), nil)
}

func startChapterModalTerminal(t *testing.T, terminal *terminalView, observeLayout func(*gocui.Gui)) *chapterModalGUI {
	t.Helper()
	master := os.NewFile(3, "pty-master")
	if master == nil {
		t.Fatal("missing PTY master descriptor")
	}
	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		master.Close()
		t.Fatalf("gocui.NewGui: %v", err)
	}
	if err := terminal.bindKeys(g); err != nil {
		g.Close()
		master.Close()
		t.Fatalf("bindKeys: %v", err)
	}
	if observeLayout != nil {
		// SetManagerFunc clears bindings; let the first layout activate them again.
		terminal.stack.Top().View.Deactivate()
		g.SetManagerFunc(func(g *gocui.Gui) error {
			if err := terminal.layout(g); err != nil {
				return err
			}
			observeLayout(g)
			return nil
		})
	}
	barrier := &chapterModalBarrier{}
	if err := g.SetKeybinding("", gocui.KeyCtrlT, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
		barrier.count.Add(1)
		return nil
	}); err != nil {
		g.Close()
		master.Close()
		t.Fatalf("bind chapter modal barrier key: %v", err)
	}
	gui := &chapterModalGUI{g: g, loop: startRealGUILoop(g), barrier: barrier, master: master}
	t.Cleanup(func() { gui.stop(t) })
	return gui
}

func (gui *chapterModalGUI) stop(t *testing.T) {
	t.Helper()
	stopErr := gui.loop.stop(gui.g)
	if stopErr != nil && !errors.Is(stopErr, gocui.ErrQuit) {
		t.Errorf("stop chapter modal MainLoop: %v", stopErr)
	}
	select {
	case <-gui.loop.done:
	default:
		fmt.Fprintf(os.Stderr, "stop chapter modal MainLoop: %v\n", stopErr)
		os.Exit(1)
	}
	if gui.cleanup != nil {
		gui.cleanup()
	}
	if gui.master != nil {
		gui.master.Close()
	}
	gui.g.Close()
}

func (gui *chapterModalGUI) send(t *testing.T, input, label string) {
	t.Helper()
	want := gui.barrier.count.Load() + 1
	writeRealGUIInput(t, gui.master, input+chapterModalBarrierKey, label)
	waitRealGUI(t, gui.g, gui.loop, label, func() bool {
		return gui.barrier.count.Load() == want
	})
}

type chapterModalSaves struct {
	mu    sync.Mutex
	calls []history.Position
	err   error
}

func (s *chapterModalSaves) record(position history.Position, _ float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, position)
	return s.err
}

func (s *chapterModalSaves) snapshot() []history.Position {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]history.Position(nil), s.calls...)
}

func (s *chapterModalSaves) setError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

type chapterModalSnapshot struct {
	width, height                                                                 int
	currentView                                                                   string
	chapterViewPos, chapterFramePos, previewViewPos, previewFramePos              [4]int
	chapterViewOK, chapterFrameOK, previewViewOK, previewFrameOK, helpViewOK      bool
	helpFrameOK                                                                   bool
	chapterBuffer, previewBuffer, helpBuffer, helpFrameBuffer                     string
	chapterFrameBuffer                                                            string
	openViewPresent, openFramePresent, helpOpen                                   bool
	chapterModalPresent, chapterSearching, openerActive, libraryAdd, themePicker  bool
	libraryScreenOpen                                                             bool
	chapterSelected, narrationPhraseOffset, currentPage, positionPage, totalPages int
	chapterQuery, pageText                                                        string
	narrationJobPresent, narrationPaused, narrationModal, narrationDialogPresent  bool
	narrationPreviewDeferred, narrationPreviewEligible                            bool
	narrationPreviewStyle                                                         gocui.Attribute
	position                                                                      history.Position
	chapterPages                                                                  []int
	saves                                                                         []history.Position
}

func chapterViewPresent(g *gocui.Gui, name string) bool { _, err := g.View(name); return err == nil }

func chapterCurrentViewName(g *gocui.Gui) string {
	if current := g.CurrentView(); current != nil {
		return current.Name()
	}
	return ""
}

func snapshotChapterModal(r *AppPresenter, g *gocui.Gui, saves *chapterModalSaves) chapterModalSnapshot {
	snap := chapterModalSnapshot{
		currentView: chapterCurrentViewName(g), openViewPresent: chapterViewPresent(g, OpenView),
		openFramePresent: chapterViewPresent(g, OpenView+"-frame"), helpOpen: r.HelpOpen,
		helpBuffer: realGUIFrameText(g, HelpPane), helpFrameBuffer: realGUIFrameText(g, HelpPane+"-frame"),
		themePicker: r.themePicker != nil, openerActive: r.opener.Active,
		libraryAdd: r.opener.LibraryAdd != nil, libraryScreenOpen: r.libraryScreen != nil,
		chapterBuffer: realGUIFrameText(g, ChapterPane), chapterFrameBuffer: realGUIFrameText(g, ChapterPane+"-frame"),
		previewBuffer:          realGUIFrameText(g, PreviewView),
		narrationDialogPresent: chapterViewPresent(g, NarrationDialogView),
		position:               r.Position, currentPage: r.CurrentPage, totalPages: r.TotalPages, saves: saves.snapshot(),
	}
	snap.width, snap.height = g.Size()
	snap.chapterViewPos, snap.chapterViewOK = realGUIViewPosition(g, ChapterPane)
	snap.chapterFramePos, snap.chapterFrameOK = realGUIViewPosition(g, ChapterPane+"-frame")
	snap.previewViewPos, snap.previewViewOK = realGUIViewPosition(g, PreviewView)
	snap.previewFramePos, snap.previewFrameOK = realGUIViewPosition(g, PreviewView+"-frame")
	_, snap.helpViewOK = realGUIViewPosition(g, HelpPane)
	_, snap.helpFrameOK = realGUIViewPosition(g, HelpPane+"-frame")
	if len(r.chapters) > 0 {
		snap.chapterPages = make([]int, len(r.chapters))
		for i := range r.chapters {
			snap.chapterPages[i] = r.chapterPage(r.chapters[i])
		}
	}
	if r.TotalPages > 0 {
		snap.positionPage = r.PageAtPosition(r.Position)
		snap.pageText = terminalForTest(r).pageText(r.CurrentPage, r.PageWidth)
	}
	if drawer := r.chapterModal; drawer != nil {
		snap.chapterModalPresent = true
		snap.chapterSelected, snap.chapterSearching, snap.chapterQuery = drawer.Selected, drawer.Searching, drawer.Query
	}
	if job := r.narration.Job; job != nil {
		snap.narrationJobPresent = true
		snap.narrationPaused = job.Playback != nil && job.Playback.Paused()
		snap.narrationModal = r.narration.Modal()
		snap.narrationPreviewDeferred = job.PreviewDeferred
		snap.narrationPreviewStyle, snap.narrationPhraseOffset = job.PreviewStyle, job.PhraseOffset
	}
	snap.narrationPreviewEligible = r.narrationPreviewEligible()
	return snap
}

func (gui *chapterModalGUI) snapshot(t *testing.T, r *AppPresenter, saves *chapterModalSaves, label string) chapterModalSnapshot {
	t.Helper()
	return realGUIUpdate(t, gui.g, gui.loop, label, func() chapterModalSnapshot { return snapshotChapterModal(r, gui.g, saves) })
}

func (gui *chapterModalGUI) waitSnapshot(t *testing.T, r *AppPresenter, saves *chapterModalSaves, label string, ready func(chapterModalSnapshot) bool) chapterModalSnapshot {
	t.Helper()
	var snap chapterModalSnapshot
	waitRealGUI(t, gui.g, gui.loop, label, func() bool { snap = snapshotChapterModal(r, gui.g, saves); return ready(snap) })
	return snap
}

type chapterPaneSample struct {
	ok      bool
	reverse [][]string
}

func sampleChapterPane(g *gocui.Gui, name string) chapterPaneSample {
	x0, y0, x1, y1, err := g.ViewPosition(name)
	if err != nil {
		return chapterPaneSample{}
	}
	columns, rows := x1-x0-1, y1-y0-1
	if columns <= 0 || rows <= 0 {
		return chapterPaneSample{}
	}
	sample := chapterPaneSample{ok: true}
	for row := 0; row < rows; row++ {
		rowSample := sampleRealGUIRow(g, name, row)
		if !rowSample.ok {
			return chapterPaneSample{}
		}
		sample.reverse = append(sample.reverse, realGUIRowReverseRuns(rowSample.cells))
	}
	return sample
}

func chapterModalReverseRows(pane chapterPaneSample) int {
	count := 0
	for _, runs := range pane.reverse {
		if len(runs) > 0 {
			count++
		}
	}
	return count
}

func chapterModalReverseText(pane chapterPaneSample) string {
	var text strings.Builder
	for _, runs := range pane.reverse {
		for _, run := range runs {
			text.WriteString(run)
		}
	}
	return text.String()
}

func chapterPaneCellRows(g *gocui.Gui, name string) ([]string, bool) {
	x0, y0, x1, y1, err := g.ViewPosition(name)
	if err != nil {
		return nil, false
	}
	columns, rows := x1-x0-1, y1-y0-1
	if columns <= 0 || rows <= 0 {
		return nil, false
	}
	result := make([]string, rows)
	for row := 0; row < rows; row++ {
		sample := sampleRealGUIRow(g, name, row)
		if !sample.ok || len(sample.cells) != columns {
			return nil, false
		}
		result[row] = realGUICellsText(sample.cells)
	}
	return result, true
}

func chapterPaneRowContaining(rows []string, want string) string {
	for _, row := range rows {
		if strings.Contains(row, want) {
			return row
		}
	}
	return ""
}

func waitChapterPaneRows(t *testing.T, gui *chapterModalGUI, view, label string, ready func([]string) bool) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var rows []string
	for {
		realGUIUpdate(t, gui.g, gui.loop, label, func() bool {
			var ok bool
			rows, ok = chapterPaneCellRows(gui.g, view)
			return ok
		})
		if len(rows) > 0 && ready(rows) {
			return rows
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: visible %s cells = %q", label, view, rows)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

type chapterHelpPair struct {
	keys, actions []string
}

var (
	chapterListHelpPairs = []chapterHelpPair{
		{keys: []string{"↑", "↓", "up", "down"}, actions: []string{"select", "sel", "choose", "navigate", "move"}},
		{keys: []string{"enter", "↵"}, actions: []string{"jump", "go to", "open", "select", "choose"}},
		{keys: []string{"/"}, actions: []string{"search", "find"}},
		{keys: []string{"esc"}, actions: []string{"close", "cancel", "exit"}},
	}
	chapterSearchHelpPairs = []chapterHelpPair{
		{keys: []string{"enter", "↵"}, actions: []string{"search", "find", "pattern", "submit"}},
		{keys: []string{"backspace", "back", "bksp", "⌫"}, actions: []string{"delete", "del", "erase", "remove", "character"}},
		{keys: []string{"esc"}, actions: []string{"close", "cancel", "exit"}},
	}
)

func chapterHelpRowMatches(row string, variants []string) bool {
	for _, variant := range variants {
		if strings.Contains(row, strings.ToLower(variant)) {
			return true
		}
	}
	return false
}

func chapterHelpPairVisible(rows []string, pair chapterHelpPair, allKeys []string) bool {
	for i, row := range rows {
		if !chapterHelpRowMatches(row, pair.keys) {
			continue
		}
		if chapterHelpRowMatches(row, pair.actions) {
			return true
		}
		for j := i + 1; j < len(rows) && j <= i+2; j++ {
			if chapterHelpRowMatches(rows[j], pair.actions) {
				return true
			}
			if chapterHelpRowMatches(rows[j], allKeys) {
				break
			}
		}
	}
	return false
}

func chapterHelpMissingPairs(rows []string, pairs []chapterHelpPair) []chapterHelpPair {
	clean := make([]string, 0, len(rows))
	for _, raw := range rows {
		if trimmed := strings.ToLower(strings.TrimSpace(raw)); trimmed != "" {
			clean = append(clean, trimmed)
		}
	}
	var allKeys []string
	for _, pair := range pairs {
		allKeys = append(allKeys, pair.keys...)
	}
	var missing []chapterHelpPair
	for _, pair := range pairs {
		if !chapterHelpPairVisible(clean, pair, allKeys) {
			missing = append(missing, pair)
		}
	}
	return missing
}

func waitChapterHelpPairCells(t *testing.T, gui *chapterModalGUI, label string, pairs []chapterHelpPair) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var rows []string
	var missing []chapterHelpPair
	for {
		ready := false
		realGUIUpdate(t, gui.g, gui.loop, label, func() bool {
			var ok bool
			rows, ok = chapterPaneCellRows(gui.g, HelpPane)
			if !ok {
				missing = pairs
				return false
			}
			missing = chapterHelpMissingPairs(rows, pairs)
			ready = len(missing) == 0
			return ready
		})
		if ready {
			return rows
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: visible help cells = %q missing key/action pairs %v", label, rows, missing)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func chapterPromptRows(rows []string) []string {
	var found []string
	for _, row := range rows {
		if strings.HasPrefix(strings.TrimSpace(row), "/") {
			found = append(found, row)
		}
	}
	return found
}

func waitChapterRenderedSelection(t *testing.T, gui *chapterModalGUI, title, label string) {
	t.Helper()
	waitRealGUI(t, gui.g, gui.loop, label, func() bool {
		pane := sampleChapterPane(gui.g, ChapterPane)
		return pane.ok && chapterModalReverseRows(pane) == 1 && strings.Contains(chapterModalReverseText(pane), title)
	})
}

func chapterModalGeometry(width, height int) (x, y, w, h int) {
	w, h = min(width, 88), min(height, max(8, height*3/4))
	return (width - w) / 2, (height - h) / 2, w, h
}

func requireChapterModalFrameGeometry(t *testing.T, label string, snap chapterModalSnapshot) {
	t.Helper()
	x, y, w, h := chapterModalGeometry(snap.width, snap.height)
	wantView, wantFrame := [4]int{x, y, x + w - 1, y + h - 1}, [4]int{x - 1, y - 1, x + w, y + h}
	if !snap.chapterViewOK || snap.chapterViewPos != wantView || !snap.chapterFrameOK || snap.chapterFramePos != wantFrame {
		t.Fatalf("%s: chapter view/frame = %v/%v present=%t/%t, want %v/%v in %dx%d",
			label, snap.chapterViewPos, snap.chapterFramePos, snap.chapterViewOK, snap.chapterFrameOK, wantView, wantFrame, snap.width, snap.height)
	}
}

func requireChapterModalPreviewGeometry(t *testing.T, label string, snap chapterModalSnapshot) {
	t.Helper()
	_, _, _, h := chapterModalGeometry(snap.width, snap.height)
	previewRows := min(10, (h-2)-2)
	if previewRows < 4 {
		if snap.previewViewOK || snap.previewFrameOK {
			t.Fatalf("%s: preview present at root height %d, want omitted", label, h)
		}
		return
	}
	if !snap.previewViewOK || !snap.previewFrameOK || snap.previewFramePos[3]-snap.previewFramePos[1]-1 != previewRows ||
		snap.previewFramePos[3] != snap.chapterFramePos[3]-1 {
		t.Fatalf("%s: preview geometry view=%t frame=%t pos=%v modalBottom=%d, want %d rows directly above modal",
			label, snap.previewViewOK, snap.previewFrameOK, snap.previewFramePos, snap.chapterFramePos[3], previewRows)
	}
}

func requireChapterModalOpen(t *testing.T, label string, snap chapterModalSnapshot) {
	t.Helper()
	if !snap.chapterModalPresent || !snap.chapterViewOK || !snap.chapterFrameOK ||
		snap.openViewPresent || snap.openFramePresent || snap.currentView != ChapterPane {
		t.Fatalf("%s: chapter modal open=%t view=%t frame=%t openBook=%t/%t current=%q, want focused chapters",
			label, snap.chapterModalPresent, snap.chapterViewOK, snap.chapterFrameOK,
			snap.openViewPresent, snap.openFramePresent, snap.currentView)
	}
}

func requireChapterModalLayout(t *testing.T, label string, snap chapterModalSnapshot) {
	t.Helper()
	requireChapterModalOpen(t, label, snap)
	requireChapterModalFrameGeometry(t, label, snap)
	requireChapterModalPreviewGeometry(t, label, snap)
	requireChapterFrame(t, label, snap)
}

func requireChapterFrame(t *testing.T, label string, snap chapterModalSnapshot) {
	t.Helper()
	lines := strings.Split(snap.chapterFrameBuffer, "\n")
	if len(lines) < 2 || lines[0] == "" {
		t.Fatalf("%s: chapter frame buffer = %q, want rounded frame", label, snap.chapterFrameBuffer)
	}
	top, bottom := lines[0], lines[len(lines)-1]
	if !strings.HasPrefix(top, "╭[Chapters]") || !strings.HasSuffix(top, "╮") ||
		!strings.HasPrefix(bottom, "╰") || !strings.HasSuffix(bottom, "╯") {
		t.Fatalf("%s: chapter frame top/footer = %q / %q, want rounded [Chapters] frame", label, top, bottom)
	}
	for _, hint := range []string{"Enter - Select", "/ Search", "Esc - Close"} {
		if !strings.Contains(bottom, hint) {
			t.Errorf("%s: chapter frame footer = %q, want %q", label, bottom, hint)
		}
	}
	for _, tab := range []string{"[Recents]", "[File System", "[Libraries]", "Tab Switch"} {
		if strings.Contains(snap.chapterFrameBuffer, tab) || strings.Contains(snap.chapterBuffer, tab) {
			t.Errorf("%s: chapter modal advertises book tab %q", label, tab)
		}
	}
}

func requireChapterListPageRows(t *testing.T, label, buffer string, titles []string, pages []int) {
	t.Helper()
	if len(pages) != len(titles) {
		t.Fatalf("%s: chapter pages = %v, want %d entries", label, pages, len(titles))
	}
	rows := strings.Split(buffer, "\n")
	for i, title := range titles {
		found := false
		for _, raw := range rows {
			trimmed := strings.TrimSpace(raw)
			if !strings.HasPrefix(trimmed, title) {
				continue
			}
			found = true
			if !strings.HasSuffix(trimmed, " "+strconv.Itoa(pages[i])) || !strings.Contains(trimmed, "...") {
				t.Fatalf("%s: chapter row %q = %q, want dotted leader ending in page %d", label, title, trimmed, pages[i])
			}
			break
		}
		if !found {
			t.Fatalf("%s: chapter list %q has no row for %q", label, buffer, title)
		}
	}
}

func requireChapterPreview(t *testing.T, label string, snap chapterModalSnapshot, title, marker string) {
	t.Helper()
	if !snap.previewViewOK || !snap.previewFrameOK {
		t.Fatalf("%s: preview missing (view=%t frame=%t), want selection preview", label, snap.previewViewOK, snap.previewFrameOK)
	}
	text := strings.ToLower(snap.previewBuffer)
	if !strings.Contains(text, strings.ToLower(title)) || !strings.Contains(text, strings.ToLower(marker)) {
		t.Fatalf("%s: preview = %q, want chapter %q marker %q", label, snap.previewBuffer, title, marker)
	}
}

func requireChapterPreviewUnchanged(t *testing.T, label string, snap chapterModalSnapshot, title, marker string, wantPosition history.Position, wantPage, wantSaves int) {
	t.Helper()
	requireChapterPreview(t, label, snap, title, marker)
	requireChapterReaderUnchanged(t, label, snap, wantPosition, wantPage, wantSaves)
}

func requireChapterHelp(t *testing.T, label string, snap chapterModalSnapshot, title string, wants, forbiddens []string) {
	t.Helper()
	if !snap.helpOpen || !snap.helpViewOK || !snap.helpFrameOK || snap.currentView != HelpPane {
		t.Fatalf("%s: help open=%t view=%t frame=%t current=%q, want focused rendered help",
			label, snap.helpOpen, snap.helpViewOK, snap.helpFrameOK, snap.currentView)
	}
	if !strings.Contains(strings.ToLower(snap.helpFrameBuffer), strings.ToLower(title)) {
		t.Fatalf("%s: help frame = %q, want title containing %q", label, snap.helpFrameBuffer, title)
	}
	lower := strings.ToLower(snap.helpBuffer)
	for _, want := range wants {
		if !strings.Contains(lower, strings.ToLower(want)) {
			t.Errorf("%s: help = %q, want %q guidance", label, snap.helpBuffer, want)
		}
	}
	for _, forbidden := range forbiddens {
		if strings.Contains(lower, strings.ToLower(forbidden)) {
			t.Errorf("%s: help = %q, must not mention %q", label, snap.helpBuffer, forbidden)
		}
	}
}

func requireChapterHelpClosed(t *testing.T, label string, snap chapterModalSnapshot, wantView string) {
	t.Helper()
	if snap.helpOpen || snap.helpViewOK || snap.helpFrameOK {
		t.Fatalf("%s: help still visible: open=%t view=%t frame=%t", label, snap.helpOpen, snap.helpViewOK, snap.helpFrameOK)
	}
	if wantView != "" && snap.currentView != wantView {
		t.Fatalf("%s: current view = %q, want %q", label, snap.currentView, wantView)
	}
}

func requireChapterSearchState(t *testing.T, label string, snap chapterModalSnapshot, query string, selected int) {
	t.Helper()
	if !snap.chapterSearching || snap.chapterQuery != query || snap.chapterSelected != selected {
		t.Fatalf("%s: search query=%q searching=%t selected=%d, want raw query %q selected %d",
			label, snap.chapterQuery, snap.chapterSearching, snap.chapterSelected, query, selected)
	}
}

func requireChapterOnlyModal(t *testing.T, label string, snap chapterModalSnapshot) {
	t.Helper()
	if snap.themePicker || snap.openerActive || snap.libraryAdd || snap.libraryScreenOpen {
		t.Fatalf("%s: reader modal leaked while chapters active: theme=%t opener=%t libraryAdd=%t library=%t", label, snap.themePicker, snap.openerActive, snap.libraryAdd, snap.libraryScreenOpen)
	}
}

func requireChapterNarrationActive(t *testing.T, label string, snap chapterModalSnapshot) {
	t.Helper()
	if !snap.narrationJobPresent || snap.narrationPaused || snap.narrationPreviewStyle != 0 ||
		snap.narrationModal || snap.narrationDialogPresent {
		t.Fatalf("%s: narration job=%t paused=%t style=%d modal=%t dialog=%t, want preserved playback", label, snap.narrationJobPresent, snap.narrationPaused, snap.narrationPreviewStyle, snap.narrationModal, snap.narrationDialogPresent)
	}
}

func requireChapterNarrationSilent(t *testing.T, label string, snap chapterModalSnapshot) {
	t.Helper()
	if snap.narrationJobPresent || snap.narrationModal || snap.narrationDialogPresent {
		t.Fatalf("%s: narration job=%t modal=%t dialog=%t, want stopped narration", label, snap.narrationJobPresent, snap.narrationModal, snap.narrationDialogPresent)
	}
}

func requireChapterPreviewPending(t *testing.T, label string, snap chapterModalSnapshot) {
	t.Helper()
	if !snap.narrationJobPresent || snap.narrationPreviewStyle == 0 ||
		snap.narrationModal || snap.narrationDialogPresent {
		t.Fatalf("%s: narration job=%t style=%d modal=%t dialog=%t, want pending preview", label, snap.narrationJobPresent, snap.narrationPreviewStyle, snap.narrationModal, snap.narrationDialogPresent)
	}
}

func requireChapterPosition(t *testing.T, label string, snap chapterModalSnapshot, wantPosition history.Position, wantSaves int) {
	t.Helper()
	if snap.position != wantPosition {
		t.Fatalf("%s: reader position = %+v, want %+v", label, snap.position, wantPosition)
	}
	if len(snap.saves) != wantSaves {
		t.Fatalf("%s: saved progress calls = %v, want %d calls", label, snap.saves, wantSaves)
	}
}

func requireChapterReaderUnchanged(t *testing.T, label string, snap chapterModalSnapshot, wantPosition history.Position, wantPage, wantSaves int) {
	t.Helper()
	if snap.position != wantPosition || snap.currentPage != wantPage {
		t.Fatalf("%s: reader position = %+v page %d, want %+v page %d", label, snap.position, snap.currentPage, wantPosition, wantPage)
	}
	if len(snap.saves) != wantSaves {
		t.Fatalf("%s: saved progress calls = %v, want %d calls", label, snap.saves, wantSaves)
	}
}

func requireChapterLogicalPage(t *testing.T, label string, snap chapterModalSnapshot, wantPosition history.Position, marker string) {
	t.Helper()
	if snap.position != wantPosition || snap.currentPage < 1 || snap.currentPage > snap.totalPages ||
		snap.currentPage != snap.positionPage || !strings.Contains(snap.pageText, marker) {
		t.Fatalf("%s: position=%+v current page=%d position page=%d total=%d text=%q, want %+v page %d passage %q",
			label, snap.position, snap.currentPage, snap.positionPage, snap.totalPages, snap.pageText,
			wantPosition, snap.positionPage, marker)
	}
}

func (gui *chapterModalGUI) waitClosed(t *testing.T, saves *chapterModalSaves, r *AppPresenter, label string) chapterModalSnapshot {
	t.Helper()
	return gui.waitSnapshot(t, r, saves, label, func(s chapterModalSnapshot) bool {
		return s.currentView == "status" && !s.chapterViewOK && !s.chapterFrameOK && !s.previewViewOK && !s.previewFrameOK && !s.chapterModalPresent
	})
}

func requireChapterModalClosed(t *testing.T, label string, snap chapterModalSnapshot) {
	t.Helper()
	if snap.chapterModalPresent || snap.chapterViewOK || snap.chapterFrameOK || snap.previewViewOK ||
		snap.previewFrameOK || snap.currentView != "status" {
		t.Fatalf("%s: modal=%t panes=%t/%t/%t/%t current=%q, want closed chapters focused on reader",
			label, snap.chapterModalPresent, snap.chapterViewOK, snap.chapterFrameOK,
			snap.previewViewOK, snap.previewFrameOK, snap.currentView)
	}
}

func chapterModalRows(titles []string, long bool) []SourceLine {
	rows := make([]SourceLine, 0, len(titles)*2)
	for i, title := range titles {
		rows = append(rows, SourceLine{Text: title, Chapter: true, ChapterStart: true, ChapterEnd: true})
		body := fmt.Sprintf("marker-%d unique chapter body", i)
		if long {
			body += " " + strings.Repeat("filler words to fill several pages ", 150)
		}
		rows = append(rows, SourceLine{Text: body, Paragraph: true})
	}
	return rows
}

func chapterModalReaderFromRows(t *testing.T, rows []SourceLine, startOffset int) (*AppPresenter, *chapterModalSaves) {
	t.Helper()
	total := 0
	for _, row := range rows {
		total += row.Span()
	}
	saves := &chapterModalSaves{}
	return &AppPresenter{Reader: Reader{Loaded: true, SourceLines: rows, TextLength: max(0, total-1), Spread: true, SavePosition: saves.record, Position: history.Position{Offset: startOffset}},
		bookPath:   filepath.Join(t.TempDir(), "chapter-modal.fb2"),
		chapters:   ChapterEntries(rows),
		themeIndex: ThemeIndexForID(DefaultThemeID),
	}, saves
}

func newChapterModalReader(t *testing.T, titles []string, long bool, startChapter int) (*AppPresenter, *chapterModalSaves) {
	t.Helper()
	rows := chapterModalRows(titles, long)
	chapters, startOffset := ChapterEntries(rows), 0
	if startChapter >= 0 && startChapter < len(chapters) {
		startOffset = chapters[startChapter].Offset
	}
	return chapterModalReaderFromRows(t, rows, startOffset)
}

type chapterModalNarration struct {
	cancel    context.CancelFunc
	cancelled atomic.Bool
	script    string
	piperLog  string
}

func newChapterModalNarration(t *testing.T) *chapterModalNarration {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "piper-fixture.sh")
	logPath := filepath.Join(dir, "piper-invocations.log")
	body := fmt.Sprintf("#!/bin/sh\nprintf 'invoked\\n' >> %q\nexit 0\n", logPath)
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatalf("write Piper fixture: %v", err)
	}
	_, cancel := context.WithCancel(context.Background())
	n := &chapterModalNarration{script: script, piperLog: logPath}
	n.cancel = func() { n.cancelled.Store(true); cancel() }
	return n
}

func (n *chapterModalNarration) install(r *AppPresenter, phraseOffset int) {
	if r.narration.Job != nil {
		r.narration.Job.Cancel()
	}
	r.narration.Engine = piper.Engine{Python: n.script, Model: "test"}
	r.narration.Job = &narrationJob{Cancel: n.cancel, Playing: true, Playback: piper.NewPlayback(), PhraseOffset: phraseOffset}
}

func (n *chapterModalNarration) invocations() int {
	data, err := os.ReadFile(n.piperLog)
	if err != nil {
		return 0
	}
	return strings.Count(string(data), "\n")
}

func waitChapterModalPiperInvocations(t *testing.T, gui *chapterModalGUI, n *chapterModalNarration, label string, want int) {
	t.Helper()
	var got int
	waitRealGUI(t, gui.g, gui.loop, label, func() bool {
		got = n.invocations()
		return got >= want
	})
	if got != want {
		t.Fatalf("%s: Piper invocations = %d, want %d", label, got, want)
	}
}

func installChapterModalNarration(t *testing.T, r *AppPresenter, phraseOffset int) *chapterModalNarration {
	t.Helper()
	n := newChapterModalNarration(t)
	n.install(r, phraseOffset)
	return n
}

func prepareChapterModalPendingPreview(t *testing.T, gui *chapterModalGUI, r *AppPresenter, label string) *chapterModalNarration {
	t.Helper()
	fixture := newChapterModalNarration(t)
	ok := realGUIUpdate(t, gui.g, gui.loop, label, func() bool {
		options := r.narrationOptions()
		start, end := r.PageStarts[max(0, r.CurrentPage-1)], r.PageStarts[min(r.CurrentPage, r.TotalPages)]
		for lineIndex := start; lineIndex < end; lineIndex++ {
			line := r.Lines[lineIndex]
			for _, from := range []int{line.Offset - 1, line.Offset} {
				if from < 0 {
					continue
				}
				phrase, found := NarrationPhrase(r.SourceLines, from, 1, options)
				if !found || r.PageAtPosition(history.Position{Offset: phrase.Start}) != r.CurrentPage {
					continue
				}
				fixture.install(r, from)
				return true
			}
		}
		return false
	})
	if !ok {
		t.Fatalf("%s: fixture has no narration phrase on reader page %d", label, r.CurrentPage)
	}
	return fixture
}

func waitChapterModalPreviewWindow(t *testing.T, gui *chapterModalGUI, r *AppPresenter, saves *chapterModalSaves, label string) chapterModalSnapshot {
	t.Helper()
	deadline := time.Now().Add(chapterModalPreviewWait)
	return gui.waitSnapshot(t, r, saves, label, func(snap chapterModalSnapshot) bool {
		return snap.narrationModal || snap.narrationDialogPresent || snap.currentView == NarrationDialogView || !time.Now().Before(deadline)
	})
}

func runChapterModalCases(t *testing.T, name string, fn func(*testing.T), cases ...string) {
	t.Helper()
	if os.Getenv(chapterModalRealGUIEnv) == "1" {
		fn(t)
		return
	}
	if len(cases) == 0 {
		runRealGUITest(t, name, 80, 24, []string{chapterModalRealGUIEnv + "=1"}, true)
		return
	}
	for _, caseName := range cases {
		tc := caseName
		t.Run(tc, func(t *testing.T) {
			runRealGUITest(t, name, 80, 24,
				[]string{chapterModalRealGUIEnv + "=1", chapterModalCaseEnv + "=" + tc}, true)
		})
	}
}

func waitChapterModalInitialLayout(t *testing.T, gui *chapterModalGUI, r *AppPresenter, label string) {
	t.Helper()
	waitRealGUI(t, gui.g, gui.loop, label, func() bool { return r.TotalPages > 0 && len(r.chapters) > 0 })
}

func TestTC01_ChapterModalOpeningPreviewCancelRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestTC01_ChapterModalOpeningPreviewCancelRealGUI", testChapterModalOpeningPreviewCancel)
}

func testChapterModalOpeningPreviewCancel(t *testing.T) {
	titles := []string{"Chapter Alpha", "Chapter Beta", "Chapter Gamma"}
	r, saves := newChapterModalReader(t, titles, true, 1)
	gui := startChapterModalGUI(t, r)
	waitChapterModalInitialLayout(t, gui, r, "initial reader layout")
	initial := gui.snapshot(t, r, saves, "initial snapshot")
	if len(initial.saves) != 0 || r.CurrentPage != initial.chapterPages[1] {
		t.Fatalf("initial reader page %d saves %v, want chapter Beta page %d with no saves", r.CurrentPage, initial.saves, initial.chapterPages[1])
	}
	wantPosition, wantPage := initial.position, initial.currentPage

	gui.send(t, "c", "open chapters")
	open := gui.waitOpen(t, r, saves, "open chapters", "marker-1")
	requireChapterModalLayout(t, "open", open)
	requireChapterListPageRows(t, "open", open.chapterBuffer, titles, open.chapterPages)
	requireChapterPreviewUnchanged(t, "open", open, titles[1], "marker-1", wantPosition, wantPage, 0)
	lowerPreview := strings.ToLower(open.previewBuffer)
	if strings.Contains(lowerPreview, "marker-0") || strings.Contains(lowerPreview, "marker-2") {
		t.Fatalf("open preview = %q, want only selected chapter Beta", open.previewBuffer)
	}
	waitChapterRenderedSelection(t, gui, titles[1], "open selected row")

	for _, step := range []struct {
		input, label string
		wait         bool
		selected     int
	}{{chapterModalDown, "move down", true, 2}, {chapterModalDown, "clamp down", false, 2},
		{chapterModalUp, "move up", true, 1}, {chapterModalUp, "move up to first", true, 0},
		{chapterModalUp, "clamp up", false, 0}} {
		marker := fmt.Sprintf("marker-%d", step.selected)
		gui.send(t, step.input, step.label)
		var snap chapterModalSnapshot
		if step.wait {
			snap = gui.waitSnapshot(t, r, saves, step.label, func(s chapterModalSnapshot) bool { return strings.Contains(s.previewBuffer, marker) })
		} else {
			snap = gui.snapshot(t, r, saves, step.label+" snapshot")
		}
		requireChapterModalOpen(t, step.label, snap)
		requireChapterPreviewUnchanged(t, step.label, snap, titles[step.selected], marker, wantPosition, wantPage, 0)
		if step.wait {
			waitChapterRenderedSelection(t, gui, titles[step.selected], step.label+" selected row")
		}
	}

	gui.send(t, chapterModalEsc, "cancel chapters")
	closed := gui.waitClosed(t, saves, r, "cancel chapters")
	requireChapterModalClosed(t, "cancel chapters", closed)
	requireChapterReaderUnchanged(t, "cancel chapters", closed, wantPosition, wantPage, 0)

	gui.send(t, "c", "reopen chapters")
	reopened := gui.waitOpen(t, r, saves, "reopen chapters", "marker-1")
	requireChapterModalLayout(t, "reopen", reopened)
	requireChapterPreviewUnchanged(t, "reopen", reopened, titles[1], "marker-1", wantPosition, wantPage, 0)
	waitChapterRenderedSelection(t, gui, titles[1], "reopen selected row")

	gui.send(t, chapterModalEsc, "close reopened chapters")
	gui.waitClosed(t, saves, r, "close reopened chapters")

	gui.send(t, "c"+chapterModalDown, "queued open and down")
	queued := gui.waitSnapshot(t, r, saves, "queued keys reach chapters", func(s chapterModalSnapshot) bool {
		return s.currentView == ChapterPane && strings.Contains(s.previewBuffer, "marker-2")
	})
	requireChapterModalOpen(t, "queued open", queued)
	requireChapterPreviewUnchanged(t, "queued open", queued, titles[2], "marker-2", wantPosition, wantPage, 0)
	waitChapterRenderedSelection(t, gui, titles[2], "queued selected row")

	gui.send(t, chapterModalEsc, "final cancel")
	final := gui.waitClosed(t, saves, r, "final cancel")
	requireChapterModalClosed(t, "final cancel", final)
	requireChapterReaderUnchanged(t, "final cancel", final, wantPosition, wantPage, 0)
}

func TestTC02_ChapterModalSearchAndJumpRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestTC02_ChapterModalSearchAndJumpRealGUI", testChapterModalSearchAndJump)
}

func testChapterModalSearchAndJump(t *testing.T) {
	titles := []string{
		"Preface Alpha",
		"Cobalt Quick Jest Lost Track",
		"Plain Middle",
		"Cobalt Quick Jest Lost Track Two",
		"Epilogue",
	}
	r, saves := newChapterModalReader(t, titles, true, 0)
	narration := installChapterModalNarration(t, r, 0)
	t.Cleanup(narration.cancel)
	gui := startChapterModalGUI(t, r)
	waitChapterModalInitialLayout(t, gui, r, "search initial layout")
	initial := gui.snapshot(t, r, saves, "search initial snapshot")
	wantPosition, wantPage := initial.position, initial.currentPage
	gui.send(t, "c", "open chapters for search")
	opened := gui.waitOpen(t, r, saves, "open chapters for search", "marker-0")
	requireChapterModalOpen(t, "search open", opened)
	requireChapterPreview(t, "search open", opened, titles[0], "marker-0")

	const longQuery = "cobalt quick jest lost track narrow"
	resizeChapterModalTerminal(t, gui, 12, 24, "narrow search list layout", ChapterPane)
	gui.send(t, "/"+longQuery, "type long narrow search query")
	narrow := gui.waitSnapshot(t, r, saves, "narrow search query", func(s chapterModalSnapshot) bool {
		return s.chapterSearching && s.chapterQuery == longQuery && s.chapterSelected == 0
	})
	requireChapterModalOpen(t, "narrow search", narrow)
	requireChapterSearchState(t, "narrow search", narrow, longQuery, 0)
	requireChapterPosition(t, "narrow search", narrow, wantPosition, 0)
	narrowRows := waitChapterPaneRows(t, gui, ChapterPane, "narrow search footer rendered", func(rows []string) bool {
		return len(chapterPromptRows(rows)) > 0
	})
	narrowPromptRows := chapterPromptRows(narrowRows)
	if len(narrowPromptRows) != 1 {
		t.Fatalf("narrow search visible prompt rows = %q, want one clipped footer", narrowPromptRows)
	}
	narrowFooterRow := narrowPromptRows[0]
	narrowFooter := []rune(narrowFooterRow)
	if len(narrowFooter) == 0 || narrowFooter[len(narrowFooter)-1] != '↓' {
		t.Fatalf("narrow search footer cells = %q, want scroll indicator on actual right edge", narrowFooterRow)
	}
	if strings.Contains(narrowFooterRow, longQuery) || !strings.Contains(narrowFooterRow, "cobalt") {
		t.Fatalf("narrow search footer cells = %q, want clipped query with scroll indicator", narrowFooterRow)
	}
	if strings.Contains(narrow.chapterBuffer, "/"+longQuery) {
		t.Fatalf("narrow search view buffer = %q, want no hidden full-prompt line beyond visible footer", narrow.chapterBuffer)
	}
	resizeChapterModalTerminal(t, gui, 80, 24, "widen search list layout", ChapterPane)
	wideRows := waitChapterPaneRows(t, gui, ChapterPane, "wide search query rendered", func(rows []string) bool {
		promptRows := chapterPromptRows(rows)
		return len(promptRows) == 1 && strings.Contains(promptRows[0], "/"+longQuery)
	})
	widePromptRows := chapterPromptRows(wideRows)
	if len(widePromptRows) != 1 || !strings.Contains(widePromptRows[0], "/"+longQuery) {
		t.Fatalf("wide search prompt rows = %q, want full query %q visible", widePromptRows, longQuery)
	}
	wide := gui.waitSnapshot(t, r, saves, "widen narrow search", func(s chapterModalSnapshot) bool {
		return s.chapterQuery == longQuery && s.chapterSearching && s.chapterSelected == 0 && s.currentPage == wantPage
	})
	requireChapterModalOpen(t, "wide narrow search", wide)
	requireChapterSearchState(t, "wide narrow search", wide, longQuery, 0)
	requireChapterPosition(t, "wide narrow search", wide, wantPosition, 0)
	requireChapterPreview(t, "wide narrow search", wide, titles[0], "marker-0")
	gui.send(t, chapterModalEsc, "close narrowed search")
	closedNarrow := gui.waitClosed(t, saves, r, "close narrowed search")
	requireChapterModalClosed(t, "close narrowed search", closedNarrow)
	requireChapterReaderUnchanged(t, "close narrowed search", closedNarrow, wantPosition, wantPage, 0)
	gui.send(t, "c", "reopen after narrow search")
	reopenedSearch := gui.waitOpen(t, r, saves, "reopen after narrow search", "marker-0")
	requireChapterModalLayout(t, "reopen after narrow search", reopenedSearch)
	requireChapterPreviewUnchanged(t, "reopen after narrow search", reopenedSearch, titles[0], "marker-0", wantPosition, wantPage, 0)

	for _, step := range []struct {
		input, label, message string
		selected              int
		narration             bool
	}{
		{"/[\r", "invalid pattern", "Invalid search pattern", 0, true},
		{"/\r", "empty pattern", "", 1, false},
		{"/zzz\r", "missing pattern", "Pattern not found", 1, false},
	} {
		gui.send(t, step.input, step.label)
		marker := fmt.Sprintf("marker-%d", step.selected)
		snap := gui.waitSnapshot(t, r, saves, step.label, func(s chapterModalSnapshot) bool {
			if step.message != "" {
				return strings.Contains(s.chapterBuffer, step.message)
			}
			return strings.Contains(s.previewBuffer, marker)
		})
		requireChapterPreviewUnchanged(t, step.label, snap, titles[step.selected], marker, wantPosition, wantPage, 0)
		if step.narration {
			requireChapterNarrationActive(t, step.label, snap)
		}
	}

	query := "c.*o.*t q.*j.*s.*l.*t.*k"
	typing := "/" + query + "界" + chapterModalBackspace2 + " " + chapterModalBackspace
	gui.send(t, typing, "type shortcut search query")
	typed := gui.waitSnapshot(t, r, saves, "typed search query shown", func(s chapterModalSnapshot) bool {
		return s.chapterSearching && s.chapterQuery == query && s.chapterSelected == 1
	})
	requireChapterModalOpen(t, "typed search", typed)
	requireChapterSearchState(t, "typed search", typed, query, 1)
	waitChapterPaneRows(t, gui, ChapterPane, "typed search query rendered", func(rows []string) bool {
		promptRows := chapterPromptRows(rows)
		return len(promptRows) == 1 && strings.Contains(promptRows[0], "/"+query)
	})
	requireChapterPreviewUnchanged(t, "typed search", typed, titles[1], "marker-1", wantPosition, wantPage, 0)
	requireChapterNarrationActive(t, "typed search", typed)
	requireChapterOnlyModal(t, "typed search", typed)
	if typed.helpOpen {
		t.Fatal("typing shortcut letters opened help")
	}
	gui.send(t, chapterModalEnter, "submit search")
	forward := gui.waitSnapshot(t, r, saves, "search forward match", func(s chapterModalSnapshot) bool {
		return s.chapterSelected == 3 && !s.chapterSearching && strings.Contains(s.previewBuffer, "marker-3")
	})
	requireChapterPreviewUnchanged(t, "forward match", forward, titles[3], "marker-3", wantPosition, wantPage, 0)
	if strings.Contains(forward.chapterBuffer, "/"+query) {
		t.Fatalf("search prompt still visible after Enter: %q", forward.chapterBuffer)
	}

	for _, step := range []struct {
		input, label string
		selected     int
	}{{"n", "repeat next", 1}, {"N", "repeat previous", 3}} {
		gui.send(t, step.input, step.label)
		marker := fmt.Sprintf("marker-%d", step.selected)
		snap := gui.waitSnapshot(t, r, saves, step.label, func(s chapterModalSnapshot) bool {
			return s.chapterSelected == step.selected && strings.Contains(s.previewBuffer, marker)
		})
		requireChapterPreviewUnchanged(t, step.label, snap, titles[step.selected], marker, wantPosition, wantPage, 0)
	}

	var expectedPosition history.Position
	var expectedPage int
	realGUIUpdate(t, gui.g, gui.loop, "expected jump target", func() bool {
		expectedPosition, expectedPage = r.chapterPosition(r.chapters[3]), r.chapterPage(r.chapters[3])
		return true
	})
	gui.send(t, chapterModalEnter, "jump to chapter")
	selected := gui.waitClosed(t, saves, r, "jump to chapter")
	requireChapterModalClosed(t, "jump to chapter", selected)
	if len(selected.saves) != 1 || selected.saves[0] != expectedPosition {
		t.Fatalf("jump saved progress = %v, want exactly %+v", selected.saves, expectedPosition)
	}
	if selected.position != expectedPosition || selected.currentPage != expectedPage {
		t.Fatalf("jump reader position = %+v page %d, want %+v page %d",
			selected.position, selected.currentPage, expectedPosition, expectedPage)
	}
	requireChapterNarrationSilent(t, "jump active narration", selected)
	if !narration.cancelled.Load() {
		t.Fatal("successful jump did not cancel active narration playback")
	}
	if got := narration.invocations(); got != 0 {
		t.Fatalf("successful chapter jump synthesized %d times, want none", got)
	}
	previewFixture := prepareChapterModalPendingPreview(t, gui, r, "prepare pending preview before jump")
	gui.send(t, chapterModalTab, "start pending preview")
	pending := gui.waitSnapshot(t, r, saves, "pending preview active", func(s chapterModalSnapshot) bool {
		return s.narrationJobPresent && s.narrationPreviewStyle != 0 && !s.narrationModal
	})
	requireChapterPreviewPending(t, "pending preview before jump", pending)
	gui.send(t, "c", "open chapters during pending preview")
	reopened := gui.waitOpen(t, r, saves, "reopen chapters during pending preview", "marker-3")
	requireChapterModalOpen(t, "reopen during pending preview", reopened)
	requireChapterPreview(t, "reopen during pending preview", reopened, titles[3], "marker-3")

	var secondPosition history.Position
	var secondPage int
	realGUIUpdate(t, gui.g, gui.loop, "second jump target", func() bool {
		secondPosition, secondPage = r.chapterPosition(r.chapters[2]), r.chapterPage(r.chapters[2])
		return true
	})
	gui.send(t, chapterModalUp, "select chapter with pending preview")
	gui.send(t, chapterModalEnter, "jump canceling pending preview")
	second := gui.waitClosed(t, saves, r, "jump with pending preview")
	requireChapterModalClosed(t, "jump with pending preview", second)
	if len(second.saves) != 2 || second.saves[1] != secondPosition {
		t.Fatalf("second jump saved progress = %v, want prior + %+v", second.saves, secondPosition)
	}
	if second.position != secondPosition || second.currentPage != secondPage {
		t.Fatalf("second jump reader position = %+v page %d, want %+v page %d",
			second.position, second.currentPage, secondPosition, secondPage)
	}
	requireChapterNarrationSilent(t, "jump pending preview", second)
	settled := waitChapterModalPreviewWindow(t, gui, r, saves, "pending preview window after jump")
	requireChapterModalClosed(t, "pending preview settled", settled)
	requireChapterNarrationSilent(t, "pending preview settled", settled)
	requireChapterReaderUnchanged(t, "pending preview settled", settled, secondPosition, secondPage, 2)
	if got := previewFixture.invocations(); got != 0 {
		t.Fatalf("jump canceling pending preview synthesized %d times, want none", got)
	}

	gui.send(t, "c", "reopen for write error")
	beforeError := gui.waitOpen(t, r, saves, "reopen write error snapshot", "marker-2")
	requireChapterModalOpen(t, "reopen write error", beforeError)
	gui.send(t, chapterModalDown, "select different chapter for write error")
	target := gui.waitSnapshot(t, r, saves, "write error target chapter", func(s chapterModalSnapshot) bool {
		return s.chapterSelected == beforeError.chapterSelected+1 && strings.Contains(s.previewBuffer, "marker-3")
	})
	requireChapterModalOpen(t, "write error target", target)
	requireChapterPreview(t, "write error target", target, titles[3], "marker-3")
	var attemptedPosition history.Position
	var attemptedPage int
	realGUIUpdate(t, gui.g, gui.loop, "write error attempted target", func() bool {
		attemptedPosition = r.chapterPosition(r.chapters[target.chapterSelected])
		attemptedPage = r.chapterPage(r.chapters[target.chapterSelected])
		return true
	})
	if attemptedPosition == beforeError.position || attemptedPage == beforeError.currentPage {
		t.Fatalf("write error fixture attempted old target %+v page %d, want a different target page", attemptedPosition, attemptedPage)
	}
	errWrite := errors.New("chapter position write failed")
	saves.setError(errWrite)
	presenterErr := realGUIUpdate(t, gui.g, gui.loop, "programmatic selection with write error", func() error {
		return r.Chapter(SelectChapter, 0)
	})
	if !errors.Is(presenterErr, errWrite) {
		t.Fatalf("programmatic selection error = %v, want %v", presenterErr, errWrite)
	}
	gui.send(t, chapterModalEnter, "select chapter with write error")
	failed := gui.waitSnapshot(t, r, saves, "failed save remains in Chapters", func(s chapterModalSnapshot) bool {
		return s.currentView == ChapterPane && strings.Contains(s.chapterBuffer, errWrite.Error())
	})
	expectedSaves := append(slices.Clone(beforeError.saves), attemptedPosition, attemptedPosition)
	if !slices.Equal(failed.saves, expectedSaves) {
		t.Fatalf("failed writes saved %v, want attempted positions %v", failed.saves, expectedSaves)
	}
	requireChapterModalOpen(t, "failed save", failed)
	requireChapterPreview(t, "failed save", failed, titles[3], "marker-3")
	if failed.chapterSelected != target.chapterSelected {
		t.Fatalf("failed write selected chapter %d, want %d", failed.chapterSelected, target.chapterSelected)
	}
	requireChapterReaderUnchanged(t, "failed save", failed, beforeError.position, beforeError.currentPage, len(expectedSaves))
	gui.send(t, chapterModalEsc, "Escape after failed chapter save")
	closed := gui.waitClosed(t, saves, r, "Escape after failed chapter save")
	requireChapterModalClosed(t, "Escape after failed chapter save", closed)
	requireChapterReaderUnchanged(t, "Escape after failed chapter save", closed, beforeError.position, beforeError.currentPage, len(expectedSaves))
}

func TestTC03_ChapterModalEmptyStatesRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestTC03_ChapterModalEmptyStatesRealGUI", testChapterModalEmptyStates,
		"unloaded", "loaded-empty")
}

func testChapterModalEmptyStates(t *testing.T) {
	switch os.Getenv(chapterModalCaseEnv) {
	case "unloaded":
		r := &AppPresenter{themeIndex: ThemeIndexForID(DefaultThemeID), workingDir: t.TempDir()}
		saves := &chapterModalSaves{}
		r.SavePosition = saves.record
		gui := startChapterModalGUI(t, r)
		waitRealGUI(t, gui.g, gui.loop, "unloaded layout", func() bool { return chapterViewPresent(gui.g, "status") })
		initial := gui.snapshot(t, r, saves, "unloaded snapshot")
		gui.send(t, "c", "c on unloaded reader")
		snap := gui.snapshot(t, r, saves, "unloaded after c snapshot")
		if snap.currentView != initial.currentView || snap.position != initial.position || snap.currentPage != initial.currentPage {
			t.Fatalf("unloaded reader changed on c: view %q -> %q, position %+v -> %+v, page %d -> %d",
				initial.currentView, snap.currentView, initial.position, snap.position, initial.currentPage, snap.currentPage)
		}
		if snap.chapterModalPresent || snap.chapterViewOK || snap.chapterFrameOK || snap.previewViewOK ||
			snap.previewFrameOK || snap.openViewPresent || snap.openFramePresent || snap.helpOpen ||
			snap.themePicker || snap.openerActive || snap.libraryAdd || snap.libraryScreenOpen || len(snap.saves) != 0 {
			t.Fatalf("unloaded c opened modal or other state: %+v", snap)
		}
	case "loaded-empty":
		rows := []SourceLine{{Text: "Body without headings", Paragraph: true}, {Text: "More body text", Paragraph: true}}
		r, saves := chapterModalReaderFromRows(t, rows, 0)
		gui := startChapterModalGUI(t, r)
		waitRealGUI(t, gui.g, gui.loop, "empty loaded layout", func() bool { return r.TotalPages > 0 })
		initial := gui.snapshot(t, r, saves, "empty loaded initial snapshot")
		if len(r.chapters) != 0 {
			t.Fatalf("empty fixture chapters = %+v, want none", r.chapters)
		}
		gui.send(t, "c", "open empty chapters")
		opened := gui.waitSnapshot(t, r, saves, "empty open snapshot", func(s chapterModalSnapshot) bool {
			return s.currentView == ChapterPane && s.chapterModalPresent && strings.Contains(s.chapterBuffer, "No chapters")
		})
		requireChapterModalOpen(t, "empty open", opened)
		requireChapterModalFrameGeometry(t, "empty open", opened)
		requireChapterFrame(t, "empty open", opened)
		if opened.previewViewOK || opened.previewFrameOK {
			t.Fatal("empty chapters showed a preview, want omitted")
		}
		requireChapterReaderUnchanged(t, "empty open", opened, initial.position, initial.currentPage, 0)

		gui.send(t, chapterModalEnter, "enter empty chapters")
		enter := gui.snapshot(t, r, saves, "empty enter snapshot")
		requireChapterModalOpen(t, "empty enter", enter)
		requireChapterReaderUnchanged(t, "empty enter", enter, initial.position, initial.currentPage, 0)

		gui.send(t, chapterModalEsc, "close empty chapters")
		closed := gui.waitClosed(t, saves, r, "close empty chapters")
		requireChapterModalClosed(t, "close empty chapters", closed)
		requireChapterReaderUnchanged(t, "close empty chapters", closed, initial.position, initial.currentPage, 0)
	default:
		t.Fatalf("unknown chapter modal empty state case %q", os.Getenv(chapterModalCaseEnv))
	}
}

func helpBufferAdvertises(buffer, key, word string) bool {
	for _, line := range strings.Split(buffer, "\n") {
		trimmed := strings.TrimSpace(line)
		fields := strings.Fields(trimmed)
		if len(fields) > 0 && fields[0] == key && strings.Contains(strings.ToLower(trimmed), strings.ToLower(word)) {
			return true
		}
	}
	return false
}

func (gui *chapterModalGUI) waitOpen(t *testing.T, r *AppPresenter, saves *chapterModalSaves, label, marker string) chapterModalSnapshot {
	t.Helper()
	return gui.waitSnapshot(t, r, saves, label, func(s chapterModalSnapshot) bool {
		return s.currentView == ChapterPane && s.chapterModalPresent && strings.Contains(s.previewBuffer, marker)
	})
}

func (gui *chapterModalGUI) waitHelpClosed(t *testing.T, r *AppPresenter, saves *chapterModalSaves, label, wantView string) chapterModalSnapshot {
	t.Helper()
	return gui.waitSnapshot(t, r, saves, label, func(s chapterModalSnapshot) bool {
		return !s.helpOpen && s.currentView == wantView && !s.helpViewOK && !s.helpFrameOK
	})
}

func resizeChapterModalTerminal(t *testing.T, gui *chapterModalGUI, width, height int, label, focus string) {
	t.Helper()
	setRealGUITerminalSize(t, width, height)
	waitRealGUI(t, gui.g, gui.loop, label, func() bool {
		w, h := gui.g.Size()
		return w == width && h == height && chapterCurrentViewName(gui.g) == focus && chapterViewPresent(gui.g, focus)
	})
}

func waitChapterHelpOpen(t *testing.T, gui *chapterModalGUI, r *AppPresenter, saves *chapterModalSaves, label string) chapterModalSnapshot {
	t.Helper()
	return gui.waitSnapshot(t, r, saves, label, func(s chapterModalSnapshot) bool {
		return s.helpOpen && s.currentView == HelpPane && s.helpViewOK && s.helpFrameOK && r.HelpOpen && chapterViewPresent(gui.g, HelpPane) && chapterViewPresent(gui.g, HelpPane+"-frame")
	})
}

func openChapterHelp(t *testing.T, gui *chapterModalGUI, r *AppPresenter, saves *chapterModalSaves, label string) chapterModalSnapshot {
	t.Helper()
	gui.send(t, "?", label)
	snap := gui.snapshot(t, r, saves, label+" snapshot")
	if !snap.helpOpen {
		t.Fatalf("%s: ? did not open contextual help", label)
	}
	return waitChapterHelpOpen(t, gui, r, saves, label+" open")
}

func TestTC04_ChapterModalHelpAndModalityRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestTC04_ChapterModalHelpAndModalityRealGUI", func(t *testing.T) {
		switch os.Getenv(chapterModalCaseEnv) {
		case "help-modality":
			testChapterModalHelpAndModality(t)
		case "pending-preview":
			testChapterModalPendingPreview(t)
		default:
			t.Fatalf("unknown chapter modal help case %q", os.Getenv(chapterModalCaseEnv))
		}
	}, "help-modality", "pending-preview")
}

func testChapterModalHelpAndModality(t *testing.T) {
	titles := []string{"Chapter Alpha", "Chapter Beta", "Chapter Gamma"}
	r, saves := newChapterModalReader(t, titles, true, 1)
	narration := installChapterModalNarration(t, r, 0)
	t.Cleanup(narration.cancel)
	gui := startChapterModalGUI(t, r)
	waitChapterModalInitialLayout(t, gui, r, "modality initial layout")
	initial := gui.snapshot(t, r, saves, "modality initial snapshot")
	if initial.currentPage != initial.chapterPages[1] {
		t.Fatalf("initial page = %d, want chapter Beta page %d", initial.currentPage, initial.chapterPages[1])
	}
	wantPosition, wantPage := initial.position, initial.currentPage

	gui.send(t, "c", "modality open chapters")
	opened := gui.waitOpen(t, r, saves, "modality open chapters", "marker-1")
	requireChapterModalOpen(t, "modality open", opened)
	requireChapterPreview(t, "modality open", opened, titles[1], "marker-1")

	gui.send(t, " ", "space in chapter list")
	space := gui.snapshot(t, r, saves, "space in chapters snapshot")
	requireChapterNarrationActive(t, "space in chapters", space)
	requireChapterPreviewUnchanged(t, "space in chapters", space, titles[1], "marker-1", wantPosition, wantPage, 0)

	listHelp := openChapterHelp(t, gui, r, saves, "chapter list help")
	requireChapterHelp(t, "chapter list help", listHelp, "Chapters", nil, chapterModalForbiddenHelp)
	waitChapterHelpPairCells(t, gui, "chapter list help pairs", chapterListHelpPairs)
	requireChapterPreviewUnchanged(t, "chapter list help", listHelp, titles[1], "marker-1", wantPosition, wantPage, 0)

	gui.send(t, "?", "dismiss chapter list help")
	listHelpClosed := gui.snapshot(t, r, saves, "chapter list help closed snapshot")
	requireChapterHelpClosed(t, "chapter list help dismissal", listHelpClosed, ChapterPane)
	requireChapterPreview(t, "chapter list help closed", listHelpClosed, titles[1], "marker-1")

	checkListHelp := func(label string, snap chapterModalSnapshot) {
		t.Helper()
		requireChapterPosition(t, label, snap, wantPosition, 0)
		if snap.chapterSelected != 1 || snap.chapterSearching || snap.chapterQuery != "" {
			t.Fatalf("%s: chapter selected=%d searching=%t query=%q, want selection 1 without search", label, snap.chapterSelected, snap.chapterSearching, snap.chapterQuery)
		}
	}
	for _, width := range []int{8, 11, 12, 15, 16, 20} {
		label := fmt.Sprintf("list help width %d", width)
		resizeChapterModalTerminal(t, gui, width, 24, label+" layout", ChapterPane)
		listHelp := openChapterHelp(t, gui, r, saves, label)
		requireChapterHelp(t, label, listHelp, "Help", nil, chapterModalForbiddenHelp)
		waitChapterHelpPairCells(t, gui, label, chapterListHelpPairs)
		checkListHelp(label, listHelp)
		dismissKey := chapterModalEsc
		if width == 8 {
			dismissKey = "?"
		}
		gui.send(t, dismissKey, label+" dismiss")
		closedList := gui.waitHelpClosed(t, r, saves, label+" closed", ChapterPane)
		requireChapterHelpClosed(t, label+" dismissal", closedList, ChapterPane)
		checkListHelp(label+" closed", closedList)
	}
	resizeChapterModalTerminal(t, gui, 80, 24, "restore list help size", ChapterPane)
	restoredList := gui.snapshot(t, r, saves, "list help restored snapshot")
	requireChapterModalLayout(t, "list help restored", restoredList)
	requireChapterPreviewUnchanged(t, "list help restored", restoredList, titles[1], "marker-1", wantPosition, wantPage, 0)

	shortcutQuery := "coqltjks"
	gui.send(t, "/"+shortcutQuery, "search shortcut characters")
	typed := gui.waitSnapshot(t, r, saves, "shortcut query visible", func(s chapterModalSnapshot) bool {
		return s.chapterSearching && s.chapterQuery == shortcutQuery && s.chapterSelected == 1
	})
	requireChapterModalOpen(t, "shortcut query", typed)
	requireChapterSearchState(t, "shortcut query", typed, shortcutQuery, 1)
	waitChapterPaneRows(t, gui, ChapterPane, "shortcut query rendered", func(rows []string) bool {
		promptRows := chapterPromptRows(rows)
		return len(promptRows) == 1 && strings.Contains(promptRows[0], "/"+shortcutQuery)
	})
	requireChapterOnlyModal(t, "shortcut query", typed)
	if typed.helpOpen {
		t.Fatal("shortcut characters opened help")
	}
	requireChapterNarrationActive(t, "shortcut query", typed)
	requireChapterPreviewUnchanged(t, "shortcut query", typed, titles[1], "marker-1", wantPosition, wantPage, 0)

	searchHelp := openChapterHelp(t, gui, r, saves, "chapter search help")
	requireChapterHelp(t, "chapter search help", searchHelp, "Chapter search", nil, chapterModalForbiddenHelp)
	waitChapterHelpPairCells(t, gui, "chapter search help pairs", chapterSearchHelpPairs)
	requireChapterSearchState(t, "chapter search help", searchHelp, shortcutQuery, 1)
	requireChapterPreview(t, "chapter search help", searchHelp, titles[1], "marker-1")

	gui.send(t, "z\r", "keys under help")
	underHelp := gui.snapshot(t, r, saves, "under help snapshot")
	requireChapterHelp(t, "under search help", underHelp, "Chapter search", nil, chapterModalForbiddenHelp)
	requireChapterSearchState(t, "under search help", underHelp, shortcutQuery, 1)
	requireChapterPreviewUnchanged(t, "under search help", underHelp, titles[1], "marker-1", wantPosition, wantPage, 0)

	gui.send(t, chapterModalEsc, "dismiss chapter search help")
	searchHelpClosed := gui.waitHelpClosed(t, r, saves, "search help closed snapshot", ChapterPane)
	requireChapterHelpClosed(t, "search help dismissal", searchHelpClosed, ChapterPane)
	requireChapterSearchState(t, "search help closed", searchHelpClosed, shortcutQuery, 1)
	requireChapterPreview(t, "search help closed", searchHelpClosed, titles[1], "marker-1")

	checkSearchHelp := func(label string, snap chapterModalSnapshot) {
		t.Helper()
		requireChapterSearchState(t, label, snap, shortcutQuery, 1)
		requireChapterPosition(t, label, snap, wantPosition, 0)
	}
	for _, width := range []int{8, 11, 12, 15, 16, 20} {
		label := fmt.Sprintf("search help width %d", width)
		resizeChapterModalTerminal(t, gui, width, 24, label+" layout", ChapterPane)
		searchHelp := openChapterHelp(t, gui, r, saves, label)
		requireChapterHelp(t, label, searchHelp, "Help", nil, chapterModalForbiddenHelp)
		waitChapterHelpPairCells(t, gui, label, chapterSearchHelpPairs)
		checkSearchHelp(label, searchHelp)
		if width == 8 {
			resizeChapterModalTerminal(t, gui, 11, 24, label+" resize to 11", HelpPane)
			resizedHelp := gui.snapshot(t, r, saves, label+" resized snapshot")
			requireChapterHelp(t, label+" resized", resizedHelp, "Help", nil, chapterModalForbiddenHelp)
			waitChapterHelpPairCells(t, gui, label+" resized", chapterSearchHelpPairs)
			checkSearchHelp(label+" resized", resizedHelp)
		}
		dismissKey := chapterModalEsc
		if width == 8 {
			dismissKey = "?"
		}
		gui.send(t, dismissKey, label+" dismiss")
		closedHelp := gui.waitHelpClosed(t, r, saves, label+" closed", ChapterPane)
		requireChapterHelpClosed(t, label+" dismissal", closedHelp, ChapterPane)
		checkSearchHelp(label+" closed", closedHelp)
	}

	resizeChapterModalTerminal(t, gui, 80, 24, "restore search help size", ChapterPane)
	restored := gui.snapshot(t, r, saves, "search help restored snapshot")
	requireChapterModalLayout(t, "search help restored", restored)
	requireChapterSearchState(t, "search help restored", restored, shortcutQuery, 1)
	requireChapterPreviewUnchanged(t, "search help restored", restored, titles[1], "marker-1", wantPosition, wantPage, 0)

	gui.send(t, chapterModalPgDn+chapterModalPgUp+chapterModalLeft+chapterModalRight+
		chapterModalTab+chapterModalBacktab+chapterModalUp+chapterModalDown, "blocked chapter keys")
	blocked := gui.snapshot(t, r, saves, "blocked keys snapshot")
	requireChapterModalOpen(t, "blocked keys", blocked)
	requireChapterOnlyModal(t, "blocked keys", blocked)
	requireChapterSearchState(t, "blocked keys", blocked, shortcutQuery, 1)
	if !blocked.narrationJobPresent || blocked.narrationPaused || blocked.narrationPreviewStyle != 0 ||
		blocked.narrationPhraseOffset != typed.narrationPhraseOffset {
		t.Fatalf("page or phrase keys affected narration: job=%t paused=%t style=%d phrase=%d want %d",
			blocked.narrationJobPresent, blocked.narrationPaused, blocked.narrationPreviewStyle,
			blocked.narrationPhraseOffset, typed.narrationPhraseOffset)
	}
	requireChapterPreviewUnchanged(t, "blocked keys", blocked, titles[1], "marker-1", wantPosition, wantPage, 0)

	gui.send(t, chapterModalEsc, "cancel active search")
	canceled := gui.waitClosed(t, saves, r, "cancel active search")
	requireChapterModalClosed(t, "cancel active search", canceled)
	requireChapterNarrationActive(t, "cancel active search", canceled)
	requireChapterReaderUnchanged(t, "cancel active search", canceled, wantPosition, wantPage, 0)

	readerHelp := openChapterHelp(t, gui, r, saves, "reader help")
	if !helpBufferAdvertises(readerHelp.helpBuffer, "c", "chapter") {
		t.Fatalf("reader help = %q, want c shortcut for chapters", readerHelp.helpBuffer)
	}
	gui.send(t, chapterModalEsc, "close reader help")
	readerHelpClosed := gui.snapshot(t, r, saves, "reader help closed snapshot")
	requireChapterHelpClosed(t, "reader help dismissal", readerHelpClosed, "status")
}

func chapterScreenRowText(g *gocui.Gui, row int) (string, bool) {
	width, height := termbox.Size()
	if width <= 0 || height <= 0 || row < 0 || row >= height {
		return "", false
	}
	buffer := termbox.CellBuffer()
	if len(buffer) < width*height {
		return "", false
	}
	cells := make([]realGUICell, width)
	for column := 0; column < width; column++ {
		cell := buffer[row*width+column]
		cells[column] = realGUICell{ch: cell.Ch, reverse: cell.Fg&termbox.AttrReverse != 0}
	}
	return realGUICellsText(cells), true
}

func waitChapterModalRenderedTitle(t *testing.T, gui *chapterModalGUI, label string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rendered := false
		realGUIUpdate(t, gui.g, gui.loop, label, func() bool {
			w, h := gui.g.Size()
			_, y, _, _ := chapterModalGeometry(w, h)
			text, ok := chapterScreenRowText(gui.g, y)
			rendered = ok && strings.Contains(text, "[Chapters]")
			return rendered
		})
		if rendered {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: rendered chapter modal title not visible", label)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func waitChapterModalReaderRedraw(t *testing.T, gui *chapterModalGUI, r *AppPresenter, saves *chapterModalSaves, label string) chapterModalSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var snap chapterModalSnapshot
	for {
		redrawn := false
		realGUIUpdate(t, gui.g, gui.loop, label, func() bool {
			snap = snapshotChapterModal(r, gui.g, saves)
			if snap.chapterModalPresent || snap.chapterViewOK || snap.chapterFrameOK ||
				snap.previewViewOK || snap.previewFrameOK || snap.helpOpen || snap.helpViewOK || snap.helpFrameOK {
				return false
			}
			_, y, _, _ := chapterModalGeometry(snap.width, snap.height)
			text, ok := chapterScreenRowText(gui.g, y)
			redrawn = ok && !strings.Contains(text, "[Chapters]")
			return redrawn
		})
		if redrawn {
			return snap
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: reader did not complete a redraw after closing chapters (current=%q)", label, snap.currentView)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func startChapterModalBookHandoff(t *testing.T, gui *chapterModalGUI, r *AppPresenter, saves *chapterModalSaves, wantPosition history.Position, label string) *chapterModalNarration {
	t.Helper()
	fixture := prepareChapterModalPendingPreview(t, gui, r, label+" prepare pending preview")
	gui.send(t, chapterModalTab, label+" start pending preview")
	pending := gui.waitSnapshot(t, r, saves, label+" pending preview", func(s chapterModalSnapshot) bool {
		return s.narrationJobPresent && s.narrationPreviewStyle != 0 && !s.narrationModal
	})
	requireChapterPreviewPending(t, label+" pending preview", pending)
	gui.send(t, "c", label+" open chapters")
	opened := gui.waitOpen(t, r, saves, label+" chapters open", "marker-1")
	requireChapterModalOpen(t, label+" chapters open", opened)
	deferred := gui.waitSnapshot(t, r, saves, label+" preview deferred", func(s chapterModalSnapshot) bool {
		return s.narrationPreviewDeferred || fixture.invocations() > 0
	})
	if got := fixture.invocations(); got != 0 {
		t.Fatalf("%s: pending preview synthesized %d times during chapters", label, got)
	}
	if !deferred.narrationPreviewDeferred || deferred.narrationModal || deferred.narrationDialogPresent {
		t.Fatalf("%s: deferred=%t modal=%t dialog=%t, want pending preview while chapters open",
			label, deferred.narrationPreviewDeferred, deferred.narrationModal, deferred.narrationDialogPresent)
	}
	requireChapterOnlyModal(t, label+" chapters", deferred)
	requireChapterPosition(t, label+" chapters", deferred, wantPosition, 0)
	return fixture
}

func verifyChapterModalBookHandoff(t *testing.T, gui *chapterModalGUI, r *AppPresenter, saves *chapterModalSaves, fixture *chapterModalNarration, wantPosition history.Position, label string) {
	t.Helper()
	book := gui.bookWaitSnapshot(t, label+" Book dialog rendered", func(s chapterBookDialogSnapshot) bool {
		return s.openViewOK && s.openFrameOK && strings.Contains(s.openFrameBuffer, "[Open Book]") && s.tabRunsOK
	})
	requireBookDialogOpen(t, label+" Book dialog", book)
	blocked := gui.waitSnapshot(t, r, saves, label+" preview waits for Book dialog", func(s chapterModalSnapshot) bool {
		return s.narrationPreviewDeferred || fixture.invocations() > 0
	})
	if got := fixture.invocations(); got != 0 {
		t.Fatalf("%s: synthesized %d times while Book dialog open", label, got)
	}
	if blocked.narrationModal || blocked.narrationDialogPresent {
		t.Fatalf("%s: opened speech dialog while Book dialog open (modal=%t dialog=%t)", label, blocked.narrationModal, blocked.narrationDialogPresent)
	}
	if !blocked.narrationPreviewDeferred {
		t.Fatalf("%s: deferred=%t, want preview pending until Book dialog closes", label, blocked.narrationPreviewDeferred)
	}
	if !blocked.openerActive || !blocked.openViewPresent || !blocked.openFramePresent ||
		blocked.chapterModalPresent || blocked.chapterViewOK || blocked.chapterFrameOK ||
		blocked.previewViewOK || blocked.previewFrameOK || blocked.currentView != OpenView {
		t.Fatalf("%s: Book dialog state: current=%q book=%t/%t chapters=%t/%t/%t preview=%t/%t",
			label, blocked.currentView, blocked.openViewPresent, blocked.openFramePresent,
			blocked.chapterModalPresent, blocked.chapterViewOK, blocked.chapterFrameOK,
			blocked.previewViewOK, blocked.previewFrameOK)
	}
	requireChapterPosition(t, label+" Book dialog", blocked, wantPosition, 0)

	gui.send(t, chapterModalEsc, label+" close Book dialog")
	dialogClosed := gui.waitSnapshot(t, r, saves, label+" Book dialog closed", func(s chapterModalSnapshot) bool {
		return !s.openerActive && !s.openViewPresent && !s.openFramePresent && s.currentView == "status"
	})
	if dialogClosed.chapterModalPresent || dialogClosed.chapterViewOK || dialogClosed.chapterFrameOK ||
		dialogClosed.previewViewOK || dialogClosed.previewFrameOK {
		t.Fatalf("%s: closing Book dialog left chapter modal = %+v", label, dialogClosed)
	}
	requireChapterPosition(t, label+" Book dialog closed", dialogClosed, wantPosition, 0)
	waitChapterModalPiperInvocations(t, gui, fixture, label+" resumes after Book dialog closes", 1)
	settled := gui.waitSnapshot(t, r, saves, label+" settled", func(s chapterModalSnapshot) bool {
		return !s.narrationJobPresent && !s.chapterModalPresent && !s.openerActive && s.currentView == "status"
	})
	requireChapterModalClosed(t, label+" settled", settled)
	requireChapterPosition(t, label+" settled", settled, wantPosition, 0)
}

func testChapterModalPendingPreview(t *testing.T) {
	titles := []string{"Chapter Alpha", "Chapter Beta", "Chapter Gamma"}
	r, saves := newChapterModalReader(t, titles, true, 1)
	narration := installChapterModalNarration(t, r, 0)
	t.Cleanup(narration.cancel)
	gui := startChapterModalGUI(t, r)
	waitChapterModalInitialLayout(t, gui, r, "pending preview initial layout")
	initial := gui.snapshot(t, r, saves, "pending preview initial snapshot")
	if initial.currentPage != initial.chapterPages[1] {
		t.Fatalf("initial page = %d, want chapter Beta page %d", initial.currentPage, initial.chapterPages[1])
	}
	wantPosition := initial.position

	phase := func(name string, withHelp bool) {
		fixture := prepareChapterModalPendingPreview(t, gui, r, name+" prepare pending preview")
		gui.send(t, chapterModalTab, name+" start pending preview")
		pending := gui.waitSnapshot(t, r, saves, name+" pending preview", func(s chapterModalSnapshot) bool {
			return s.narrationJobPresent && s.narrationPreviewStyle != 0 && !s.narrationModal
		})
		requireChapterPreviewPending(t, name+" pending preview", pending)
		if got := fixture.invocations(); got != 0 {
			t.Fatalf("%s: Piper invoked %d times before opening chapters", name, got)
		}

		gui.send(t, "c", name+" open chapters during preview")
		opened := gui.waitOpen(t, r, saves, name+" chapters open", "marker-1")
		requireChapterModalOpen(t, name+" chapters open", opened)
		if withHelp {
			help := openChapterHelp(t, gui, r, saves, name+" chapter help during preview")
			requireChapterHelp(t, name+" help", help, "Chapters", []string{"select", "search", "close"}, chapterModalForbiddenHelp)
		}
		late := gui.waitSnapshot(t, r, saves, name+" preview deferred", func(s chapterModalSnapshot) bool {
			return s.narrationPreviewDeferred || fixture.invocations() > 0
		})
		if got := fixture.invocations(); got != 0 {
			t.Fatalf("%s: pending preview synthesized %d times during chapters/help", name, got)
		}
		if late.narrationModal || late.narrationDialogPresent {
			t.Fatalf("%s: pending preview opened speech dialog (modal=%t dialog=%t current=%q)",
				name, late.narrationModal, late.narrationDialogPresent, late.currentView)
		}
		if !late.narrationPreviewDeferred {
			t.Fatalf("%s: pending preview deferred=%t, want deferred while chapters/help visible", name, late.narrationPreviewDeferred)
		}
		if withHelp {
			requireChapterHelp(t, name+" preview settled", late, "Chapters", []string{"select", "search", "close"}, chapterModalForbiddenHelp)
		} else {
			requireChapterModalOpen(t, name+" preview settled", late)
		}
		requireChapterOnlyModal(t, name+" preview settled", late)
		requireChapterPosition(t, name+" preview settled", late, wantPosition, 0)

		if withHelp {
			gui.send(t, chapterModalEsc, name+" close help")
			helpClosed := gui.waitHelpClosed(t, r, saves, name+" help closed", ChapterPane)
			requireChapterHelpClosed(t, name+" help dismissal", helpClosed, ChapterPane)
			requireChapterModalOpen(t, name+" help dismissed", helpClosed)
			requireChapterPosition(t, name+" help dismissed", helpClosed, wantPosition, 0)
			if got := fixture.invocations(); got != 0 {
				t.Fatalf("%s: help dismissal synthesized preview %d times", name, got)
			}
		}
		if got := fixture.invocations(); got != 0 {
			t.Fatalf("%s: preview synthesized before ordinary Esc %d times", name, got)
		}

		gui.send(t, chapterModalEsc, name+" close chapters")
		closed := gui.waitClosed(t, saves, r, name+" closed")
		requireChapterModalClosed(t, name+" closed", closed)
		if closed.narrationModal || closed.narrationDialogPresent {
			t.Fatalf("%s: closing chapters opened speech dialog (modal=%t dialog=%t)", name, closed.narrationModal, closed.narrationDialogPresent)
		}
		requireChapterPosition(t, name+" closed", closed, wantPosition, 0)
		waitChapterModalPiperInvocations(t, gui, fixture, name+" ordinary Esc resumes preview", 1)
		resumed := gui.snapshot(t, r, saves, name+" resumed snapshot")
		requireChapterPosition(t, name+" resumed", resumed, wantPosition, 0)
	}

	phase("chapters during preview", false)
	phase("help during preview", true)

	for _, handoff := range []struct {
		name          string
		redrawBetween bool
	}{
		{name: "intervening reader redraw close chapters then open Book", redrawBetween: true},
		{name: "single-write Esc+o close chapters and open Book", redrawBetween: false},
	} {
		label := handoff.name
		fixture := startChapterModalBookHandoff(t, gui, r, saves, wantPosition, label)
		if handoff.redrawBetween {
			waitChapterModalRenderedTitle(t, gui, label+" chapter title")
			writeRealGUIInput(t, gui.master, chapterModalEsc, label+" Esc close chapters")
			redrawn := waitChapterModalReaderRedraw(t, gui, r, saves, label+" completed reader redraw")
			if !redrawn.narrationPreviewEligible {
				t.Fatalf("%s: completed reader redraw left pending preview ineligible (modal=%t dialog=%t current=%q), want eligible reader before o",
					label, redrawn.narrationModal, redrawn.narrationDialogPresent, redrawn.currentView)
			}
			requireChapterPreviewPending(t, label+" reader redraw", redrawn)
			if got := fixture.invocations(); got != 0 {
				t.Fatalf("%s: synthesized %d times during completed reader redraw before Book", label, got)
			}
			gui.send(t, "o", label+" open Book after reader redraw")
		} else {
			gui.send(t, chapterModalEsc+"o", label+" Esc+o")
		}
		verifyChapterModalBookHandoff(t, gui, r, saves, fixture, wantPosition, label)
	}
}

func TestTC05_ChapterModalResizeRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestTC05_ChapterModalResizeRealGUI", testChapterModalResize)
}

func testChapterModalResize(t *testing.T) {
	titles := []string{"Chapter Alpha", "Chapter Beta", "Chapter Gamma"}
	const marker = "marker-1"
	rows, offset := chapterModalRows(titles, true), 0
	for _, row := range rows {
		if strings.HasPrefix(row.Text, marker+" ") {
			break
		}
		offset += row.Span()
	}
	r, saves := chapterModalReaderFromRows(t, rows, offset)
	gui := startChapterModalGUI(t, r)
	waitChapterModalInitialLayout(t, gui, r, "resize initial layout")
	initial := gui.snapshot(t, r, saves, "resize initial snapshot")
	wantPosition, initialPage := initial.position, initial.currentPage
	if initial.currentPage != initial.chapterPages[1] || !strings.Contains(initial.pageText, marker) {
		t.Fatalf("initial page %d text %q, want chapter Beta page %d passage %q", initial.currentPage, initial.pageText, initial.chapterPages[1], marker)
	}
	requireChapterPosition(t, "resize initial", initial, wantPosition, 0)

	gui.send(t, "c", "resize open chapters")
	opened := gui.waitOpen(t, r, saves, "resize open chapters", marker)
	requireChapterModalLayout(t, "resize open", opened)
	requireChapterListPageRows(t, "resize open", opened.chapterBuffer, titles, opened.chapterPages)
	requireChapterPreviewUnchanged(t, "resize open", opened, titles[1], marker, wantPosition, initialPage, 0)

	setRealGUITerminalSize(t, 80, ChapterDialogMinHeight)
	listOnly := gui.waitSnapshot(t, r, saves, "resize list only", func(s chapterModalSnapshot) bool {
		w, h := gui.g.Size()
		return w == 80 && h == ChapterDialogMinHeight && s.currentView == ChapterPane && s.chapterModalPresent
	})
	requireChapterModalLayout(t, "list only", listOnly)
	requireChapterListPageRows(t, "list only", listOnly.chapterBuffer, titles[:2], listOnly.chapterPages[:2])
	if listOnly.positionPage == initialPage || listOnly.chapterPages[1] == initial.chapterPages[1] {
		t.Fatalf("resize fixture did not change reading/chapter page: reading %d->%d chapter %d->%d",
			initialPage, listOnly.positionPage, initial.chapterPages[1], listOnly.chapterPages[1])
	}
	requireChapterLogicalPage(t, "list only", listOnly, wantPosition, marker)
	if len(listOnly.saves) != 0 {
		t.Fatalf("resize to list only saved progress %v", listOnly.saves)
	}
	waitChapterRenderedSelection(t, gui, titles[1], "list only selected row")

	gui.send(t, chapterModalDown, "list only down")
	down := gui.waitSnapshot(t, r, saves, "list only down snapshot", func(s chapterModalSnapshot) bool { return s.chapterSelected == 2 && !s.previewViewOK })
	requireChapterLogicalPage(t, "list only down", down, wantPosition, marker)
	waitChapterRenderedSelection(t, gui, titles[2], "list only down selected row")

	gui.send(t, chapterModalUp, "list only up")
	up := gui.waitSnapshot(t, r, saves, "list only up snapshot", func(s chapterModalSnapshot) bool { return s.chapterSelected == 1 && !s.previewViewOK })
	requireChapterLogicalPage(t, "list only up", up, wantPosition, marker)
	waitChapterRenderedSelection(t, gui, titles[1], "list only up selected row")

	closedAt := func(height int, label string) chapterModalSnapshot {
		return gui.waitSnapshot(t, r, saves, label, func(s chapterModalSnapshot) bool {
			w, h := gui.g.Size()
			return w == 80 && h == height && s.currentView == "status"
		})
	}
	setRealGUITerminalSize(t, 80, ChapterDialogMinHeight-1)
	below := closedAt(ChapterDialogMinHeight-1, "resize below minimum")
	requireChapterModalClosed(t, "resize below minimum", below)
	requireChapterLogicalPage(t, "resize below minimum", below, wantPosition, marker)
	if len(below.saves) != 0 {
		t.Fatalf("resize below minimum saved progress %v", below.saves)
	}

	setRealGUITerminalSize(t, 80, 24)
	restored := closedAt(24, "resize restored")
	requireChapterModalClosed(t, "resize restored", restored)
	if restored.positionPage != initialPage || !strings.Contains(restored.pageText, marker) {
		t.Fatalf("restored page %d text %q, want original page %d passage %q",
			restored.positionPage, restored.pageText, initialPage, marker)
	}
	requireChapterReaderUnchanged(t, "resize restored", restored, wantPosition, initialPage, 0)

	gui.send(t, "c", "reopen for resize help")
	reopened := gui.waitOpen(t, r, saves, "reopen resize chapters", marker)
	requireChapterModalOpen(t, "reopen resize", reopened)
	openChapterHelp(t, gui, r, saves, "help before under-min resize")

	setRealGUITerminalSize(t, 80, ChapterDialogMinHeight-1)
	belowHelp := closedAt(ChapterDialogMinHeight-1, "resize below minimum with help")
	requireChapterModalClosed(t, "resize below minimum with help", belowHelp)
	requireChapterHelpClosed(t, "resize below minimum with help", belowHelp, "status")
	requireChapterLogicalPage(t, "resize below minimum with help", belowHelp, wantPosition, marker)

	setRealGUITerminalSize(t, 80, 24)
	final := closedAt(24, "resize restored with help")
	requireChapterModalClosed(t, "resize restored with help", final)
	requireChapterReaderUnchanged(t, "resize restored with help", final, wantPosition, initialPage, 0)
	if !strings.Contains(final.pageText, marker) {
		t.Fatalf("final restored page text = %q, want reading passage %q", final.pageText, marker)
	}
}

type chapterBookDialogSnapshot struct {
	currentView               string
	openViewOK, openFrameOK   bool
	openBuffer                string
	openFrameBuffer           string
	tabBuffer                 string
	tabRuns                   []string
	tabRunsOK                 bool
	chapterView, chapterFrame bool
	previewView, previewFrame bool
}

func snapshotChapterBookDialog(g *gocui.Gui) chapterBookDialogSnapshot {
	snap := chapterBookDialogSnapshot{
		currentView: chapterCurrentViewName(g), openBuffer: realGUIFrameText(g, OpenView),
		openFrameBuffer: realGUIFrameText(g, OpenView+"-frame"),
		chapterView:     chapterViewPresent(g, ChapterPane), chapterFrame: chapterViewPresent(g, ChapterPane+"-frame"),
		previewView: chapterViewPresent(g, PreviewView), previewFrame: chapterViewPresent(g, PreviewView+"-frame"),
	}
	_, snap.openViewOK = realGUIViewPosition(g, OpenView)
	_, snap.openFrameOK = realGUIViewPosition(g, OpenView+"-frame")
	if lines := strings.Split(snap.openBuffer, "\n"); len(lines) > 0 {
		snap.tabBuffer = lines[0]
	}
	_, snap.tabRuns, snap.tabRunsOK = sampleChapterBookTabs(g)
	return snap
}

func (gui *chapterModalGUI) bookWaitSnapshot(t *testing.T, label string, ready func(chapterBookDialogSnapshot) bool) chapterBookDialogSnapshot {
	t.Helper()
	var snap chapterBookDialogSnapshot
	waitRealGUI(t, gui.g, gui.loop, label, func() bool {
		snap = snapshotChapterBookDialog(gui.g)
		return ready(snap)
	})
	return snap
}

func sampleChapterBookTabs(g *gocui.Gui) (string, []string, bool) {
	row := sampleRealGUIRow(g, OpenView, 0)
	if !row.ok {
		return "", nil, false
	}
	return realGUICellsText(row.cells), realGUIRowReverseRuns(row.cells), true
}

func chapterTabRunsContain(runs []string, label string) bool {
	return slices.ContainsFunc(runs, func(run string) bool { return strings.Contains(run, label) })
}

func requireBookDialogOpen(t *testing.T, label string, snap chapterBookDialogSnapshot) {
	t.Helper()
	if snap.currentView != OpenView || !snap.openViewOK || !snap.openFrameOK ||
		snap.chapterView || snap.chapterFrame || snap.previewView || snap.previewFrame {
		t.Fatalf("%s: book dialog view=%q panes=%t/%t chapterChrome=%t/%t/%t/%t",
			label, snap.currentView, snap.openViewOK, snap.openFrameOK,
			snap.chapterView, snap.chapterFrame, snap.previewView, snap.previewFrame)
	}
	for _, text := range []string{snap.tabBuffer, snap.openBuffer, snap.openFrameBuffer} {
		if strings.Contains(text, "[Chapters]") {
			t.Fatalf("%s: book dialog advertised removed Chapters tab in %q", label, text)
		}
	}
}

func requireBookTabSelected(t *testing.T, label string, snap chapterBookDialogSnapshot, want string) {
	t.Helper()
	if !snap.tabRunsOK || !chapterTabRunsContain(snap.tabRuns, want) {
		t.Fatalf("%s: focused tab runs = %q, want %q selected", label, snap.tabRuns, want)
	}
}

func TestTC06_BookDialogSeparationRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestTC06_BookDialogSeparationRealGUI", testChapterBookDialogSeparation,
		"no-history-no-libraries", "history-only", "libraries-only",
		"loaded-with-history-and-libraries", "queued-oc-recents")
}

func (gui *chapterModalGUI) waitBookTab(t *testing.T, label, want string) chapterBookDialogSnapshot {
	t.Helper()
	return gui.bookWaitSnapshot(t, label, func(s chapterBookDialogSnapshot) bool { return s.tabRunsOK && chapterTabRunsContain(s.tabRuns, want) })
}

func testChapterBookDialogSeparation(t *testing.T) {
	caseName := os.Getenv(chapterModalCaseEnv)
	var hasHistory, hasLibraries, loaded, queuedOC bool
	switch caseName {
	case "no-history-no-libraries":
	case "history-only":
		hasHistory = true
	case "libraries-only":
		hasLibraries = true
	case "loaded-with-history-and-libraries":
		hasHistory, hasLibraries, loaded = true, true, true
	case "queued-oc-recents":
		hasHistory, loaded, queuedOC = true, true, true
	default:
		t.Fatalf("unknown book dialog case %q", caseName)
	}

	configDir, stateDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("LOCALAPPDATA", homeDir)
	t.Setenv("USERPROFILE", homeDir)

	launchDir := filepath.Join(t.TempDir(), "launch")
	startDir := filepath.Join(t.TempDir(), "configured")
	for _, dir := range []string{filepath.Join(launchDir, "launch-marker"), filepath.Join(startDir, "start-marker")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if hasHistory {
		session, _, err := history.OpenBook(book.Location{Path: filepath.Join(launchDir, "recent.fb2")}, "Recent Author", "Recent Book")
		if err != nil {
			t.Fatalf("record history: %v", err)
		}
		if err := session.Close(); err != nil {
			t.Fatalf("close history session: %v", err)
		}
	}
	if hasLibraries {
		registry, err := library.NewRegistry()
		if err != nil {
			t.Fatalf("new registry: %v", err)
		}
		if err := registry.Add(context.Background(), t.TempDir(), "Registered Library"); err != nil {
			t.Fatalf("add library: %v", err)
		}
	}

	r := &AppPresenter{workingDir: launchDir, startDir: startDir, themeIndex: ThemeIndexForID(DefaultThemeID)}
	saves := &chapterModalSaves{}
	if loaded {
		rows := chapterModalRows([]string{"Alpha", "Beta"}, false)
		r.Loaded, r.bookPath = true, filepath.Join(launchDir, "current.fb2")
		r.SourceLines, r.chapters = rows, ChapterEntries(rows)
		for _, row := range rows {
			r.TextLength += row.Span()
		}
		r.TextLength = max(0, r.TextLength-1)
		r.SavePosition = saves.record
	}
	expected := []string{"[Recents]", "[File System", "[Libraries]"}
	if !hasHistory {
		expected = expected[1:]
	}
	if !hasLibraries {
		expected = expected[:len(expected)-1]
	}

	gui := startChapterModalGUI(t, r)
	requireLaunch := func(label string, snap chapterBookDialogSnapshot) {
		t.Helper()
		requireBookDialogOpen(t, label, snap)
		requireBookTabSelected(t, label, snap, "[File System")
		if !strings.Contains(snap.openBuffer, "launch-marker") || strings.Contains(snap.openBuffer, "start-marker") {
			t.Fatalf("%s: browsed %q, want launch directory marker only", label, snap.openBuffer)
		}
	}
	if queuedOC {
		waitRealGUI(t, gui.g, gui.loop, "queued oc reader layout", func() bool {
			return chapterViewPresent(gui.g, "status") && r.TotalPages > 0
		})
		gui.send(t, "oc", "queued open book and launch directory")
		queued := gui.bookWaitSnapshot(t, "queued oc renders File System selection", func(s chapterBookDialogSnapshot) bool {
			return s.currentView == OpenView && s.openViewOK && s.openFrameOK &&
				strings.Contains(s.openFrameBuffer, "[Open Book]") &&
				s.tabRunsOK && chapterTabRunsContain(s.tabRuns, "[File System") &&
				strings.Contains(s.openBuffer, "launch-marker")
		})
		requireLaunch("queued oc", queued)
		recents, files := strings.Index(queued.tabBuffer, "[Recents]"), strings.Index(queued.tabBuffer, "[File System")
		if recents < 0 || files < 0 || recents > files {
			t.Fatalf("queued oc tab row = %q, want Recents available before File System", queued.tabBuffer)
		}
		if len(saves.snapshot()) != 0 {
			t.Fatalf("queued oc wrote progress %v", saves.snapshot())
		}
		return
	}

	gui.send(t, "o", "open book dialog")
	opened := gui.bookWaitSnapshot(t, "book dialog rendered", func(s chapterBookDialogSnapshot) bool {
		return s.currentView == OpenView && s.openViewOK && s.openFrameOK &&
			strings.Contains(s.openFrameBuffer, "[Open Book]") &&
			strings.Contains(s.openBuffer, "[File System") && chapterTabRunsContain(s.tabRuns, expected[0])
	})
	requireBookDialogOpen(t, "book dialog", opened)
	requireBookTabSelected(t, "book dialog", opened, expected[0])
	previousIndex := -1
	for _, label := range expected {
		index := strings.Index(opened.tabBuffer, label)
		if index < 0 || index <= previousIndex {
			t.Fatalf("tab row = %q, want %q in order", opened.tabBuffer, expected)
		}
		previousIndex = index
	}

	for i := 1; i < len(expected); i++ {
		gui.send(t, chapterModalTab, fmt.Sprintf("cycle tab %d", i))
		gui.waitBookTab(t, fmt.Sprintf("tab %d focused", i), expected[i])
	}
	gui.send(t, chapterModalTab, "wrap tabs")
	gui.waitBookTab(t, "wrapped first tab focused", expected[0])

	gui.send(t, "c", "open book launch directory")
	files := gui.bookWaitSnapshot(t, "book dialog launch directory", func(s chapterBookDialogSnapshot) bool {
		return s.currentView == OpenView && s.openViewOK && s.openFrameOK &&
			chapterTabRunsContain(s.tabRuns, "[File System") && strings.Contains(s.openBuffer, "launch-marker")
	})
	requireLaunch("launch directory", files)
}

func TestHelpTakesFocusInSameEventBatch(t *testing.T) {
	runChapterModalCases(t, "TestHelpTakesFocusInSameEventBatch", func(t *testing.T) {
		r, saves := newChapterModalReader(t, []string{"Chapter Alpha", "Chapter Beta"}, true, 0)
		gui := startChapterModalGUI(t, r)
		waitChapterModalInitialLayout(t, gui, r, "initial reader layout")
		setRealGUITerminalSize(t, 62, 5)
		waitRealGUI(t, gui.g, gui.loop, "short viewport", func() bool {
			w, h := gui.g.Size()
			return w == 62 && h == 5
		})
		gui.send(t, "?"+chapterModalDown, "open and scroll Help")
		snap := waitChapterHelpOpen(t, gui, r, saves, "Help after batched input")
		if strings.Contains(snap.helpBuffer, "Next page") || !strings.Contains(snap.helpBuffer, "Select visible text") {
			t.Fatalf("Help top did not scroll after entry: %q", snap.helpBuffer)
		}
	})
}

func TestBookTabBindingHandoffInSameEventBatch(t *testing.T) {
	runChapterModalCases(t, "TestBookTabBindingHandoffInSameEventBatch", func(t *testing.T) {
		state, files := t.TempDir(), t.TempDir()
		for _, key := range []string{"XDG_STATE_HOME", "XDG_CONFIG_HOME", "HOME", "LOCALAPPDATA", "USERPROFILE"} {
			t.Setenv(key, state)
		}
		session, _, err := history.OpenBook(book.Location{Path: filepath.Join(files, "recent.fb2")}, "Author", "Recent")
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Close(); err != nil {
			t.Fatal(err)
		}
		r, _ := newChapterModalReader(t, []string{"Chapter Alpha"}, false, 0)
		r.startDir, r.workingDir = files, files
		sequence := "o" + chapterModalTab
		if os.Getenv(chapterModalCaseEnv) == "preentered" {
			for _, action := range []BookDialogAction{ShowBookDialog, NextBookTab} {
				if err := r.BookDialog(action); err != nil {
					t.Fatal(err)
				}
			}
			sequence = ""
		}
		gui := startChapterModalGUI(t, r)
		waitChapterModalInitialLayout(t, gui, r, "initial reader layout")
		gui.send(t, sequence+"m"+chapterModalTab+"m"+chapterModalTab, "switch book tabs and toggle filename")
		snapshot := gui.bookWaitSnapshot(t, "File System selected at end of batch", func(s chapterBookDialogSnapshot) bool {
			return s.currentView == OpenView && s.tabRunsOK && chapterTabRunsContain(s.tabRuns, "[File System")
		})
		requireBookDialogOpen(t, "batched tab handoff", snapshot)
		realGUIUpdate(t, gui.g, gui.loop, "check filename preference", func() bool {
			route := r.stack.Sibling(bookdialog.RecentsRoute)
			if route == nil {
				t.Error("the Recents route was not retained")
			} else if view, ok := route.View.(bookdialog.BookDialogView); !ok || view.Tab != bookdialog.RecentsTab {
				t.Errorf("Recents has view %+v, want the Recents view", route.View)
			}
			if !r.opener.ShowFilename {
				t.Error("expected m to toggle filenames on File System only")
			}
			return true
		})
	}, "keyboard", "preentered")
}

func TestReaderFocusAfterFirstLayout(t *testing.T) {
	runChapterModalCases(t, "TestReaderFocusAfterFirstLayout", func(t *testing.T) {
		r, _ := newChapterModalReader(t, []string{"Chapter Alpha"}, false, 0)
		gui := startChapterModalGUI(t, r)
		waitChapterModalInitialLayout(t, gui, r, "first reader layout")
		current := realGUIUpdate(t, gui.g, gui.loop, "initial pane focus", func() string {
			return chapterCurrentViewName(gui.g)
		})
		if current != readerRoute {
			t.Fatalf("initial focus = %q, want %q", current, readerRoute)
		}
	})
}
