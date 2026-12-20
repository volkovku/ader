package library

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	progressTablePad     = 12
	progressSchema       = "AUTHOR;TITLE;FILE;EXT"
	progressScannerBytes = 64 * 1024
)

func progressTitle(prefix string, index int) string {
	return fmt.Sprintf("%s %04d %s", prefix, index, strings.Repeat("x", progressTablePad))
}

func progressTable(prefix string, rows int) []byte {
	var table strings.Builder
	for index := 0; index < rows; index++ {
		table.WriteString(inpxRow(
			"Author "+prefix,
			progressTitle(prefix, index),
			fmt.Sprintf("%s%04d", strings.ToLower(prefix), index),
			"fb2",
		))
		table.WriteByte('\n')
	}
	return []byte(table.String())
}

func progressExtraTable() []byte {
	return bytes.Repeat([]byte("ignored extra table row\n"), 8192)
}

func progressIgnoredTable(rows int) []byte {
	var table strings.Builder
	for index := 0; index < rows; index++ {
		table.WriteString(inpxRow(
			fmt.Sprintf("Ignored Author %04d", index),
			"Ignored "+strings.Repeat("x", 512),
			fmt.Sprintf("ignored%04d", index),
			"pdf",
		))
		table.WriteByte('\n')
	}
	return []byte(table.String())
}

func requireProgressStart(t *testing.T, events []IndexProgress) {
	t.Helper()
	if len(events) == 0 {
		t.Fatal("no progress events reported, want initial INPX reading 0%")
	}
	want := IndexProgress{Stage: IndexReadingINPX, Percent: 0}
	if events[0] != want {
		t.Fatalf("first progress event = %+v, want %+v", events[0], want)
	}
}

func validateProgressEvents(t *testing.T, events []IndexProgress) (reading, building []uint8) {
	t.Helper()
	lastReading, lastBuilding := -1, -1
	seenBuilding := false
	for index, event := range events {
		switch event.Stage {
		case IndexReadingINPX:
			if seenBuilding {
				t.Errorf("event %d %+v reported reading after building", index, event)
			}
			if event.Percent > 100 {
				t.Errorf("event %d reading percent = %d, want at most 100", index, event.Percent)
			}
			if int(event.Percent) <= lastReading {
				t.Errorf("event %d reading percent = %d, want strictly greater than previous %d", index, event.Percent, lastReading)
			}
			lastReading = int(event.Percent)
			reading = append(reading, event.Percent)
		case IndexBuilding:
			seenBuilding = true
			if event.Percent > 100 {
				t.Errorf("event %d building percent = %d, want at most 100", index, event.Percent)
			}
			if int(event.Percent) <= lastBuilding {
				t.Errorf("event %d building percent = %d, want strictly greater than previous %d", index, event.Percent, lastBuilding)
			}
			lastBuilding = int(event.Percent)
			building = append(building, event.Percent)
		default:
			t.Errorf("event %d has unknown stage %d", index, event.Stage)
		}
	}
	if len(reading) > 0 && reading[0] != 0 {
		t.Errorf("first reading percent = %d, want 0", reading[0])
	}
	if len(building) > 0 {
		if len(reading) == 0 || reading[len(reading)-1] != 100 {
			t.Errorf("building progress %v reported after reading percentages %v, want reading completion 100 first", building, reading)
		}
		if building[0] != 0 {
			t.Errorf("first building percent = %d, want 0", building[0])
		}
	}
	return reading, building
}

func requireProgressCompletion(t *testing.T, events []IndexProgress) (reading, building []uint8) {
	t.Helper()
	reading, building = validateProgressEvents(t, events)
	if len(reading) == 0 || reading[len(reading)-1] != 100 {
		t.Fatalf("reading percentages = %v, want completion 100 as last reading event", reading)
	}
	completions := 0
	for _, percent := range reading {
		if percent == 100 {
			completions++
		}
	}
	if completions != 1 {
		t.Errorf("reading percentages = %v, want exactly one completion 100", reading)
	}
	return reading, building
}

func requireBuildingCompletion(t *testing.T, building []uint8, wantIntermediate bool) {
	t.Helper()
	if len(building) == 0 || building[len(building)-1] != 100 {
		t.Fatalf("building percentages = %v, want completion 100", building)
	}
	completions := 0
	intermediate := false
	for _, percent := range building {
		if percent == 100 {
			completions++
		}
		if percent > 0 && percent < 100 {
			intermediate = true
		}
	}
	if completions != 1 {
		t.Errorf("building percentages = %v, want exactly one completion 100", building)
	}
	if wantIntermediate && !intermediate {
		t.Errorf("building percentages = %v, want at least one intermediate percentage", building)
	}
	if !wantIntermediate && len(building) != 2 {
		t.Errorf("building percentages = %v, want exactly [0 100]", building)
	}
}

func hasBuildingBetween(building []uint8, low, high uint8) bool {
	for _, percent := range building {
		if percent > low && percent < high {
			return true
		}
	}
	return false
}

func TestTC06_INPXProgressUsesByteWeightingAndPublishesAfterBuilding(t *testing.T) {
	root := t.TempDir()
	// Seed a prior INPX snapshot so the building callback can observe that the
	// new snapshot is not visible until finalization succeeds.
	writeZipMembers(t, filepath.Join(root, "a.inpx"),
		zipTestEntry{name: "structure.info", data: []byte(progressSchema)},
		zipTestEntry{name: "a.inp", data: []byte(inpxRow("Old Author", "Old Snapshot", "old", "fb2") + "\n")},
	)
	dir := newTestDirectory(t, root)
	if err := dir.Reindex(context.Background()); err != nil {
		t.Fatal(err)
	}
	oldStatus := dir.Status()
	if !oldStatus.Indexed || !oldStatus.INPX || oldStatus.BookCount != 1 {
		t.Fatalf("prior INPX status = %+v, want indexed one-book INPX snapshot", oldStatus)
	}
	oldEntries := searchCatalog(t, dir, "Old Snapshot")
	if len(oldEntries) != 1 {
		t.Fatalf("prior search entries = %+v, want the old book", oldEntries)
	}

	// Put ignored bytes ahead of accepted rows so the first scanner read is
	// larger than its buffer and consists of data the importer still counts.
	tableA := append(progressIgnoredTable(192), progressTable("Alpha", 800)...)
	tableB := progressTable("Beta", 300)
	const acceptedBooks = 800 + 300
	if len(tableA) <= progressScannerBytes || len(tableB) == 0 {
		t.Fatalf("fixture table sizes = (%d, %d), want first archive larger than the %d-byte scanner buffer and non-empty second archive", len(tableA), len(tableB), progressScannerBytes)
	}
	budgetA, budgetB := float64(len(tableA)), float64(len(tableB))
	total := budgetA + budgetB
	boundary := min(99, int(100*budgetA/total))
	if boundary <= 50 || boundary >= 99 {
		t.Fatalf("archive boundary percent = %d from budgets (%.0f, %.0f), want an asymmetric intermediate boundary other than file-count 50%%", boundary, budgetA, budgetB)
	}
	writeZipMembers(t, filepath.Join(root, "a.inpx"),
		zipTestEntry{name: "structure.info", data: []byte(progressSchema)},
		zipTestEntry{name: "a.inp", data: tableA},
		zipTestEntry{name: "extra.inp", data: progressExtraTable()},
	)
	writeZipMembers(t, filepath.Join(root, "b.inpx"),
		zipTestEntry{name: "structure.info", data: []byte(progressSchema)},
		zipTestEntry{name: "b.inp", data: tableB},
		zipTestEntry{name: "extra.inp", data: progressExtraTable()},
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var events []IndexProgress
	var buildingZeroSeen bool
	var finalBuildingCount int
	var buildingZeroStatus, finalStatus IndexStatus
	var buildingZeroOld, buildingZeroNew, finalOld, finalNew searchOutcome
	report := func(progress IndexProgress) {
		events = append(events, progress)
		if progress.Stage != IndexBuilding {
			return
		}
		switch progress.Percent {
		case 0:
			buildingZeroSeen = true
			buildingZeroStatus = awaitLibraryCall(t, startLibraryCall(dir.Status))
			buildingZeroOld = awaitLibraryCall(t, startSearch(dir, context.Background(), "Old Snapshot"))
			buildingZeroNew = awaitLibraryCall(t, startSearch(dir, context.Background(), progressTitle("Alpha", 0)))
		case 100:
			finalBuildingCount++
			cancel()
			finalStatus = awaitLibraryCall(t, startLibraryCall(dir.Status))
			finalOld = awaitLibraryCall(t, startSearch(dir, context.Background(), "Old Snapshot"))
			finalNew = awaitLibraryCall(t, startSearch(dir, context.Background(), progressTitle("Alpha", 0)))
		}
	}
	if err := dir.ReindexWithProgress(ctx, report); err != nil {
		t.Fatalf("ReindexWithProgress canceled from final building callback returned %v, want nil", err)
	}

	requireProgressStart(t, events)
	reading, building := requireProgressCompletion(t, events)
	requireBuildingCompletion(t, building, true)
	if len(reading) < 3 {
		t.Fatalf("reading percentages = %v, want start, intermediate boundary and completion", reading)
	}
	for _, percent := range reading[:len(reading)-1] {
		if percent >= 100 {
			t.Errorf("reading percentages = %v, want 100 only on completion", reading)
		}
	}
	boundarySeen := false
	beforeBoundary := false
	for _, percent := range reading {
		if int(percent) == boundary {
			boundarySeen = true
		}
		if percent > 0 && int(percent) < boundary {
			beforeBoundary = true
		}
	}
	if !boundarySeen {
		t.Errorf("reading percentages = %v, want archive boundary %d%% from byte budgets, not file-count weighting", reading, boundary)
	}
	if !beforeBoundary {
		t.Errorf("reading percentages = %v, want a streaming event strictly before first archive boundary %d%%", reading, boundary)
	}
	if !hasBuildingBetween(building, 0, 5) {
		t.Errorf("building percentages = %v, want a partial first pass strictly between 0%% and 5%%", building)
	}
	// With 1,100 inputs, input preparation occupies 10%-17% of the first
	// search pass while tokenization occupies 19%-31%; the first sample after
	// 256 tokens is 21%. Requiring that exact sampled point proves document
	// building advanced rather than only input preparation.
	const tokenizationSample uint8 = 21
	tokenizationSeen := false
	for _, percent := range building {
		if percent == tokenizationSample {
			tokenizationSeen = true
			break
		}
	}
	if !tokenizationSeen {
		t.Errorf("building percentages = %v, want sampled tokenization percent %d inside the 19%%-31%% tokenization span for 1,100 inputs", building, tokenizationSample)
	}
	if !buildingZeroSeen {
		t.Error("building start callback was never observed")
	}
	if finalBuildingCount != 1 {
		t.Errorf("building 100 callback count = %d, want exactly 1", finalBuildingCount)
	}
	if buildingZeroStatus != oldStatus {
		t.Errorf("status during building 0 = %+v, want prior snapshot %+v", buildingZeroStatus, oldStatus)
	}
	if buildingZeroOld.err != nil || len(buildingZeroOld.entries) != 1 {
		t.Errorf("old snapshot search during building 0 = %+v, %v, want prior book", buildingZeroOld.entries, buildingZeroOld.err)
	}
	if buildingZeroNew.err != nil || len(buildingZeroNew.entries) != 0 {
		t.Errorf("new snapshot search during building 0 = %+v, %v, want no new book before publication", buildingZeroNew.entries, buildingZeroNew.err)
	}
	if !finalStatus.Indexed || !finalStatus.INPX || finalStatus.BookCount != acceptedBooks ||
		finalStatus.SkippedINPXFiles != 0 || finalStatus.SkippedINPXRows != 0 {
		t.Errorf("status at building 100 = %+v, want published %d-book INPX snapshot without warnings", finalStatus, acceptedBooks)
	}
	if finalOld.err != nil || len(finalOld.entries) != 0 {
		t.Errorf("old snapshot search at building 100 = %+v, %v, want old book replaced", finalOld.entries, finalOld.err)
	}
	if finalNew.err != nil || len(finalNew.entries) != 1 ||
		finalNew.entries[0].Metadata.Title != progressTitle("Alpha", 0) {
		t.Errorf("new snapshot search at building 100 = %+v, %v, want published Alpha title", finalNew.entries, finalNew.err)
	}

	finalFinalStatus := dir.Status()
	if !finalFinalStatus.Indexed || !finalFinalStatus.INPX || finalFinalStatus.BookCount != acceptedBooks ||
		finalFinalStatus.SkippedINPXFiles != 0 || finalFinalStatus.SkippedINPXRows != 0 {
		t.Fatalf("final status = %+v, want indexed %d-book INPX snapshot without warnings", finalFinalStatus, acceptedBooks)
	}
	if !finalFinalStatus.IndexedAt.After(oldStatus.IndexedAt) {
		t.Errorf("final IndexedAt = %v, want after prior %v", finalFinalStatus.IndexedAt, oldStatus.IndexedAt)
	}
	if entries := searchCatalog(t, dir, "Old Snapshot"); len(entries) != 0 {
		t.Errorf("final snapshot still contains old book: %+v", entries)
	}
	for _, wantTitle := range []string{progressTitle("Alpha", 0), progressTitle("Beta", 299)} {
		entries := searchCatalog(t, dir, wantTitle)
		if len(entries) != 1 || entries[0].Metadata.Title != wantTitle {
			t.Errorf("Search(%q) = %+v, want one entry titled %q", wantTitle, entries, wantTitle)
		}
	}
}

func TestTC07_INPXProgressSuccessFailureAndOrdinaryOutcomes(t *testing.T) {
	schema := []byte(progressSchema)

	t.Run("empty readable INPX reaches building", func(t *testing.T) {
		root := t.TempDir()
		writeZipMembers(t, filepath.Join(root, "empty.inpx"),
			zipTestEntry{name: "structure.info", data: schema},
			zipTestEntry{name: "empty.inp", data: nil},
		)
		dir := newTestDirectory(t, root)
		var events []IndexProgress
		if err := dir.ReindexWithProgress(context.Background(), func(progress IndexProgress) {
			events = append(events, progress)
		}); err != nil {
			t.Fatal(err)
		}
		requireProgressStart(t, events)
		reading, building := requireProgressCompletion(t, events)
		requireBuildingCompletion(t, building, false)
		if len(reading) != 2 || reading[0] != 0 || reading[1] != 100 {
			t.Errorf("reading percentages = %v, want [0 100] for a zero-byte INPX table", reading)
		}
		if len(building) != 2 || building[0] != 0 || building[1] != 100 {
			t.Errorf("building percentages = %v, want exactly [0 100] for an empty INPX", building)
		}
		status := dir.Status()
		if !status.Indexed || !status.INPX || status.BookCount != 0 || status.SkippedINPXFiles != 0 || status.SkippedINPXRows != 0 {
			t.Errorf("empty INPX status = %+v, want indexed empty INPX snapshot without warnings", status)
		}
	})

	t.Run("unreadable INPX mixed with good archive keeps warnings and builds", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "broken.inpx"), []byte("not a zip catalog"), 0600); err != nil {
			t.Fatal(err)
		}
		goodTable := append(progressTable("Good", 300), []byte(inpxRow("Bad Author", "Missing Locator", "", "fb2")+"\n")...)
		writeZipMembers(t, filepath.Join(root, "good.inpx"),
			zipTestEntry{name: "structure.info", data: schema},
			zipTestEntry{name: "a.inp", data: goodTable},
		)
		dir := newTestDirectory(t, root)
		var events []IndexProgress
		if err := dir.ReindexWithProgress(context.Background(), func(progress IndexProgress) {
			events = append(events, progress)
		}); err != nil {
			t.Fatal(err)
		}
		requireProgressStart(t, events)
		_, building := requireProgressCompletion(t, events)
		requireBuildingCompletion(t, building, true)
		status := dir.Status()
		if !status.Indexed || !status.INPX || status.BookCount != 300 ||
			status.SkippedINPXFiles != 1 || status.SkippedINPXRows != 1 {
			t.Fatalf("mixed status = %+v, want 300 good books with one skipped file and one skipped row", status)
		}
		if entries := searchCatalog(t, dir, progressTitle("Good", 0)); len(entries) != 1 || entries[0].Metadata.Title != progressTitle("Good", 0) {
			t.Errorf("Search(Good 0000) = %+v, want the readable archive entry", entries)
		}
		if entries := searchCatalog(t, dir, "Missing Locator"); len(entries) != 0 {
			t.Errorf("Search(Missing Locator) = %+v, want malformed row omitted", entries)
		}
	})

	t.Run("only unreadable INPX never reports completion or building", func(t *testing.T) {
		root := t.TempDir()
		writeLibraryFile(t, root, "book.fb2", fb2Fixture("Filesystem Book", ""))
		for _, name := range []string{"alpha.inpx", "beta.inpx"} {
			if err := os.WriteFile(filepath.Join(root, name), []byte("not a zip catalog"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		dir := newTestDirectory(t, root)
		var events []IndexProgress
		err := dir.ReindexWithProgress(context.Background(), func(progress IndexProgress) {
			events = append(events, progress)
		})
		if !errors.Is(err, ErrInvalidINPX) {
			t.Fatalf("ReindexWithProgress error = %v, want ErrInvalidINPX", err)
		}
		requireProgressStart(t, events)
		reading, building := validateProgressEvents(t, events)
		if len(building) != 0 {
			t.Errorf("events = %+v, want no building stage for all-invalid INPX", events)
		}
		for _, percent := range reading {
			if percent == 100 {
				t.Errorf("events = %+v, want no reading completion for all-invalid INPX", events)
			}
		}
		if message := err.Error(); !strings.Contains(message, "alpha.inpx") || !strings.Contains(message, "beta.inpx") {
			t.Errorf("error %q missing unreadable archive names", message)
		}
		if got := dir.Status(); got != (IndexStatus{}) {
			t.Errorf("status after all-invalid INPX = %+v, want zero", got)
		}
	})

	t.Run("ordinary refresh reports no events", func(t *testing.T) {
		root := t.TempDir()
		writeLibraryFile(t, root, "book.fb2", fb2Fixture("Ordinary Book", ""))
		dir := newTestDirectory(t, root)
		var events []IndexProgress
		if err := dir.ReindexWithProgress(context.Background(), func(progress IndexProgress) {
			events = append(events, progress)
		}); err != nil {
			t.Fatal(err)
		}
		if len(events) != 0 {
			t.Fatalf("ordinary refresh events = %+v, want none", events)
		}
		status := dir.Status()
		if !status.Indexed || status.INPX || status.BookCount != 1 {
			t.Errorf("ordinary status = %+v, want indexed one-book filesystem snapshot", status)
		}
		if entries := searchCatalog(t, dir, "Ordinary Book"); len(entries) != 1 {
			t.Errorf("Search(Ordinary Book) = %+v, want filesystem book", entries)
		}
	})
}

func TestTC08_INPXProgressCancellationKeepsPriorSnapshot(t *testing.T) {
	root := t.TempDir()
	catalogPath := filepath.Join(root, "catalog.inpx")
	writeZipMembers(t, catalogPath,
		zipTestEntry{name: "structure.info", data: []byte(progressSchema)},
		zipTestEntry{name: "a.inp", data: tableText(
			inpxRow("Stable Author", "Old Stable", "stable", "fb2"),
			inpxRow("Warning Author", "Missing Locator", "", "fb2"),
		)},
	)
	dir := newTestDirectory(t, root)
	if err := dir.Reindex(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := dir.Status()
	if !before.Indexed || !before.INPX || before.BookCount != 1 || before.SkippedINPXRows != 1 {
		t.Fatalf("prior status = %+v, want one-book INPX snapshot with retained row warning", before)
	}
	oldEntries := searchCatalog(t, dir, "Old Stable")
	if len(oldEntries) != 1 {
		t.Fatalf("prior search entries = %+v, want old stable book", oldEntries)
	}

	newTable := append(progressIgnoredTable(192), progressTable("New", 300)...)
	if len(newTable) <= progressScannerBytes {
		t.Fatalf("replacement table = %d bytes, want larger than the %d-byte scanner buffer", len(newTable), progressScannerBytes)
	}
	writeZipMembers(t, catalogPath,
		zipTestEntry{name: "structure.info", data: []byte(progressSchema)},
		zipTestEntry{name: "a.inp", data: newTable},
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var events []IndexProgress
	canceledFromCallback := false
	report := func(progress IndexProgress) {
		events = append(events, progress)
		// A single archive's archive-boundary cap is 99%; cancel strictly below
		// it so cancellation interrupts table reading rather than import finish.
		if !canceledFromCallback && progress.Stage == IndexReadingINPX && progress.Percent > 0 && progress.Percent < 99 {
			canceledFromCallback = true
			cancel()
		}
	}
	err := dir.ReindexWithProgress(ctx, report)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("in-flight canceled ReindexWithProgress error = %v, want context.Canceled", err)
	}
	if !canceledFromCallback {
		t.Fatalf("events = %+v, want an intermediate reading percentage to cancel from", events)
	}
	requireProgressStart(t, events)
	reading, building := validateProgressEvents(t, events)
	if len(building) != 0 {
		t.Errorf("events = %+v, want no building stage after cancellation", events)
	}
	for _, percent := range reading {
		if percent == 100 {
			t.Errorf("events = %+v, want no reading completion after cancellation", events)
		}
	}
	if got := dir.Status(); got != before {
		t.Errorf("status after canceled refresh = %+v, want unchanged %+v", got, before)
	}
	afterOld := searchCatalog(t, dir, "Old Stable")
	if len(afterOld) != 1 || afterOld[0].ID.Key != oldEntries[0].ID.Key || afterOld[0].Metadata.Title != oldEntries[0].Metadata.Title {
		t.Errorf("old snapshot after canceled refresh = %+v, want unchanged %+v", afterOld, oldEntries)
	}
	if entries := searchCatalog(t, dir, "New 0000"); len(entries) != 0 {
		t.Errorf("canceled refresh published new entries: %+v", entries)
	}

	preCtx, preCancel := context.WithCancel(context.Background())
	preCancel()
	// A pre-canceled call must not perform I/O or emit progress; removing the
	// root proves the call did not scan or preflight it.
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	var preEvents []IndexProgress
	err = dir.ReindexWithProgress(preCtx, func(progress IndexProgress) {
		preEvents = append(preEvents, progress)
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled ReindexWithProgress error = %v, want context.Canceled", err)
	}
	if len(preEvents) != 0 {
		t.Errorf("pre-canceled attempt events = %+v, want none", preEvents)
	}
	if got := dir.Status(); got != before {
		t.Errorf("status after pre-canceled attempt = %+v, want unchanged %+v", got, before)
	}
	assertSearchKeys(t, dir, "Old Stable", oldEntries[0].ID.Key)
	if entries := searchCatalog(t, dir, "New 0000"); len(entries) != 0 {
		t.Errorf("pre-canceled attempt published new entries: %+v", entries)
	}
}

func TestTC11_INPXBuildingCancellationKeepsPriorSnapshot(t *testing.T) {
	root := t.TempDir()
	catalogPath := filepath.Join(root, "catalog.inpx")
	writeZipMembers(t, catalogPath,
		zipTestEntry{name: "structure.info", data: []byte(progressSchema)},
		zipTestEntry{name: "a.inp", data: tableText(
			inpxRow("Old Author", "Old Snapshot", "old", "fb2"),
			inpxRow("Old Warning", "Missing Locator", "", "fb2"),
		)},
	)
	dir := newTestDirectory(t, root)
	if err := dir.Reindex(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := dir.Status()
	if !before.Indexed || !before.INPX || before.BookCount != 1 || before.SkippedINPXRows != 1 {
		t.Fatalf("prior status = %+v, want one-book INPX snapshot with retained row warning", before)
	}
	oldEntries := searchCatalog(t, dir, "Old Snapshot")
	if len(oldEntries) != 1 {
		t.Fatalf("prior search entries = %+v, want old snapshot book", oldEntries)
	}
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	writeZipMembers(t, catalogPath,
		zipTestEntry{name: "structure.info", data: []byte(progressSchema)},
		zipTestEntry{name: "a.inp", data: progressTable("New", 400)},
	)

	assertPrior := func(label string) {
		t.Helper()
		if got := dir.Status(); got != before {
			t.Errorf("%s: status = %+v, want unchanged prior %+v", label, got, before)
		}
		afterOld := searchCatalog(t, dir, "Old Snapshot")
		if len(afterOld) != 1 || afterOld[0].ID.Key != oldEntries[0].ID.Key || afterOld[0].Metadata.Title != oldEntries[0].Metadata.Title {
			t.Errorf("%s: old snapshot search = %+v, want unchanged %+v", label, afterOld, oldEntries)
		}
		if entries := searchCatalog(t, dir, progressTitle("New", 0)); len(entries) != 0 {
			t.Errorf("%s: canceled refresh published new entries: %+v", label, entries)
		}
	}

	t.Run("cancel at building 0", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var events []IndexProgress
		canceled := false
		err := dir.ReindexWithProgress(ctx, func(progress IndexProgress) {
			events = append(events, progress)
			if !canceled && progress.Stage == IndexBuilding && progress.Percent == 0 {
				canceled = true
				cancel()
			}
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ReindexWithProgress error = %v, want context.Canceled", err)
		}
		if !canceled {
			t.Fatalf("events = %+v, want a building 0 callback to cancel from", events)
		}
		requireProgressStart(t, events)
		reading, building := requireProgressCompletion(t, events)
		if len(reading) == 0 || reading[len(reading)-1] != 100 {
			t.Errorf("reading percentages = %v, want completion 100 before building", reading)
		}
		if len(building) != 1 || building[0] != 0 {
			t.Errorf("building percentages = %v, want exactly [0] after canceling at building 0", building)
		}
		if len(events) == 0 || events[len(events)-1] != (IndexProgress{Stage: IndexBuilding}) {
			t.Errorf("events after canceling at building 0 = %+v, want no subsequent construction progress", events)
		}
		assertPrior("cancel at building 0")
	})

	t.Run("cancel from strictly intermediate building progress", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var events []IndexProgress
		canceledAt := -1
		err := dir.ReindexWithProgress(ctx, func(progress IndexProgress) {
			events = append(events, progress)
			if canceledAt < 0 && progress.Stage == IndexBuilding && progress.Percent > 0 && progress.Percent < 100 {
				canceledAt = len(events) - 1
				cancel()
			}
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ReindexWithProgress error = %v, want context.Canceled", err)
		}
		if canceledAt < 0 {
			t.Fatalf("events = %+v, want a strictly intermediate building percentage to cancel from", events)
		}
		if len(events) != canceledAt+1 {
			t.Errorf("events after canceling at index %d = %+v, want no subsequent construction progress", canceledAt, events[canceledAt+1:])
		}
		requireProgressStart(t, events)
		reading, building := requireProgressCompletion(t, events)
		if len(reading) == 0 || reading[len(reading)-1] != 100 {
			t.Errorf("reading percentages = %v, want completion 100 before building", reading)
		}
		if len(building) == 0 {
			t.Fatal("no building percentages reported before intermediate cancellation")
		}
		last := building[len(building)-1]
		if last == 0 || last >= 100 {
			t.Errorf("last building percent before cancellation = %d, want strictly intermediate", last)
		}
		for _, percent := range building {
			if percent == 100 {
				t.Errorf("building percentages = %v, want no completion 100 after canceled construction", building)
			}
		}
		assertPrior("intermediate building cancellation")
	})
}
