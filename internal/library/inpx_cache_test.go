package library

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func writeCacheINPXCatalog(t *testing.T, path, fileKey, author, title string) {
	t.Helper()
	writeZipMembers(t, path,
		zipTestEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER")},
		zipTestEntry{name: "catalog.inp", data: tableText(
			inpxRow(author, title, fileKey, "fb2", ""),
		)},
	)
}

func requireCacheBuildCompletion(t *testing.T, events []IndexProgress, label string) {
	t.Helper()
	reading, building := validateProgressEvents(t, events)
	if len(reading) == 0 || reading[len(reading)-1] != 100 {
		t.Fatalf("%s: reading percentages = %v, want completion 100", label, reading)
	}
	if len(building) == 0 || building[len(building)-1] != 100 {
		t.Fatalf("%s: building percentages = %v, want completion 100", label, building)
	}
	if len(events) == 0 {
		t.Fatalf("%s: no progress events reported", label)
	}
	if last := events[len(events)-1]; last != (IndexProgress{Stage: IndexBuilding, Percent: 100}) {
		t.Fatalf("%s: last progress event = %+v, want building 100", label, last)
	}
}

func TestTC01_INPXCacheReusesUnchangedSnapshot(t *testing.T) {
	ctx := context.Background()

	t.Run("lazily indexed catalog", func(t *testing.T) {
		root := t.TempDir()
		catalogPath := filepath.Join(root, "catalog.inpx")
		writeCacheINPXCatalog(t, catalogPath, "lazy", "Lazy Author", "Lazy Catalog Book")

		dir := newTestDirectory(t, root)
		initialEntries := searchCatalog(t, dir, "Lazy Catalog Book")
		if len(initialEntries) != 1 || initialEntries[0].ID.Key != "lazy.fb2" {
			t.Fatalf("lazy search entries = %+v, want lazy.fb2", initialEntries)
		}
		status := dir.Status()
		if !status.Indexed || !status.INPX || status.BookCount != 1 {
			t.Fatalf("lazy status = %+v, want indexed one-book INPX snapshot", status)
		}

		mutations := []struct {
			name  string
			apply func()
		}{
			{name: "change catalog mtime", apply: func() {
				stamp := time.Unix(1_700_000_000, 0)
				if err := os.Chtimes(catalogPath, stamp, stamp); err != nil {
					t.Fatal(err)
				}
			}},
			{name: "add normal book", apply: func() {
				writeLibraryFile(t, root, "added.fb2", fb2Fixture("Added Filesystem Book", ""))
			}},
			{name: "add volume archive", apply: func() {
				writeZipMembers(t, filepath.Join(root, "volume.zip"),
					zipTestEntry{name: "inside.fb2", data: []byte(fb2Book("Volume Book", "Volume body"))},
				)
			}},
			{name: "add nested INPX", apply: func() {
				writeCacheINPXCatalog(t, filepath.Join(root, "nested", "nested.inpx"),
					"nested", "Nested Author", "Nested Catalog Book")
			}},
		}
		for _, mutation := range mutations {
			mutation.apply()
			var events []IndexProgress
			if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
				events = append(events, progress)
			}); err != nil {
				t.Fatalf("%s: PrepareWithProgress: %v", mutation.name, err)
			}
			if len(events) != 0 {
				t.Fatalf("%s: progress events = %+v, want none on cache hit", mutation.name, events)
			}
			if got := dir.Status(); got != status {
				t.Fatalf("%s: status = %+v, want unchanged %+v", mutation.name, got, status)
			}
			if got := searchCatalog(t, dir, "Lazy Catalog Book"); !reflect.DeepEqual(got, initialEntries) {
				t.Fatalf("%s: search entries = %+v, want unchanged %+v", mutation.name, got, initialEntries)
			}
		}
	})

	t.Run("initially prepared empty catalog", func(t *testing.T) {
		root := t.TempDir()
		catalogPath := filepath.Join(root, "empty.inpx")
		writeZipMembers(t, catalogPath,
			zipTestEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER")},
			zipTestEntry{name: "empty.inp"},
		)

		dir := newTestDirectory(t, root)
		var initialEvents []IndexProgress
		if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
			initialEvents = append(initialEvents, progress)
		}); err != nil {
			t.Fatal(err)
		}
		requireCacheBuildCompletion(t, initialEvents, "initial empty catalog prepare")
		status := dir.Status()
		if !status.Indexed || !status.INPX || status.BookCount != 0 {
			t.Fatalf("empty catalog status = %+v, want indexed empty INPX snapshot", status)
		}
		initialEntries := searchCatalog(t, dir, "anything")
		if len(initialEntries) != 0 {
			t.Fatalf("empty catalog search entries = %+v, want none", initialEntries)
		}

		mutations := []struct {
			name  string
			apply func()
		}{
			{name: "change catalog mtime", apply: func() {
				stamp := time.Unix(1_700_000_000, 0)
				if err := os.Chtimes(catalogPath, stamp, stamp); err != nil {
					t.Fatal(err)
				}
			}},
			{name: "add normal book", apply: func() {
				writeLibraryFile(t, root, "added.fb2", fb2Fixture("Added Filesystem Book", ""))
			}},
			{name: "add volume archive", apply: func() {
				writeZipMembers(t, filepath.Join(root, "volume.zip"),
					zipTestEntry{name: "inside.fb2", data: []byte(fb2Book("Volume Book", "Volume body"))},
				)
			}},
			{name: "add nested INPX", apply: func() {
				writeCacheINPXCatalog(t, filepath.Join(root, "nested", "nested.inpx"),
					"nested", "Nested Author", "Nested Catalog Book")
			}},
		}
		for _, mutation := range mutations {
			mutation.apply()
			var events []IndexProgress
			if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
				events = append(events, progress)
			}); err != nil {
				t.Fatalf("%s: PrepareWithProgress: %v", mutation.name, err)
			}
			if len(events) != 0 {
				t.Fatalf("%s: progress events = %+v, want none on cache hit", mutation.name, events)
			}
			if got := dir.Status(); got != status {
				t.Fatalf("%s: status = %+v, want unchanged %+v", mutation.name, got, status)
			}
			gotEntries := searchCatalog(t, dir, "anything")
			if !reflect.DeepEqual(gotEntries, initialEntries) {
				t.Fatalf("%s: search entries = %+v, want unchanged %+v", mutation.name, gotEntries, initialEntries)
			}
		}
	})
}

func TestTC02_INPXCacheDetectsSameSizeSameMtimeContentChange(t *testing.T) {
	root := t.TempDir()
	catalogPath := filepath.Join(root, "catalog.inpx")
	storedEntries := func(title string) []zipTestEntry {
		return []zipTestEntry{
			{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER"), stored: true},
			{name: "catalog.inp", data: tableText(
				inpxRow("Cache Author", title, "book", "fb2", ""),
			), stored: true},
		}
	}

	const oldTitle = "Old Cache Title"
	const newTitle = "New Cache Title"
	if len(oldTitle) != len(newTitle) {
		t.Fatalf("fixture titles differ in length: %q vs %q", oldTitle, newTitle)
	}
	writeZipMembers(t, catalogPath, storedEntries(oldTitle)...)
	oldBytes, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	fixedTime := time.Unix(1_650_000_000, 0)
	if err := os.Chtimes(catalogPath, fixedTime, fixedTime); err != nil {
		t.Fatal(err)
	}
	beforeInfo, err := os.Stat(catalogPath)
	if err != nil {
		t.Fatal(err)
	}

	dir := newTestDirectory(t, root)
	ctx := context.Background()
	if err := dir.PrepareWithProgress(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if entries := searchCatalog(t, dir, oldTitle); len(entries) != 1 || entries[0].Metadata.Title != oldTitle {
		t.Fatalf("initial search = %+v, want one %q entry", entries, oldTitle)
	}

	replacementPath := filepath.Join(t.TempDir(), "replacement.inpx")
	writeZipMembers(t, replacementPath, storedEntries(newTitle)...)
	newBytes, err := os.ReadFile(replacementPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(newBytes) != len(oldBytes) {
		t.Fatalf("replacement raw size = %d, want %d", len(newBytes), len(oldBytes))
	}
	if bytes.Equal(newBytes, oldBytes) {
		t.Fatal("replacement catalog bytes are identical to original")
	}
	if err := os.WriteFile(catalogPath, newBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(catalogPath, beforeInfo.ModTime(), beforeInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	afterInfo, err := os.Stat(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	if afterInfo.Size() != beforeInfo.Size() || !afterInfo.ModTime().Equal(beforeInfo.ModTime()) {
		t.Fatalf("replacement metadata = size %d mtime %v, want size %d mtime %v",
			afterInfo.Size(), afterInfo.ModTime(), beforeInfo.Size(), beforeInfo.ModTime())
	}

	var events []IndexProgress
	if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
		events = append(events, progress)
	}); err != nil {
		t.Fatal(err)
	}
	requireCacheBuildCompletion(t, events, "same-size same-mtime replacement prepare")
	if entries := searchCatalog(t, dir, oldTitle); len(entries) != 0 {
		t.Fatalf("search for old title = %+v, want no entries", entries)
	}
	entries := searchCatalog(t, dir, newTitle)
	if len(entries) != 1 || entries[0].Metadata.Title != newTitle {
		t.Fatalf("search for new title = %+v, want one %q entry", entries, newTitle)
	}
	status := dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != 1 {
		t.Fatalf("status after replacement = %+v, want indexed one-book INPX snapshot", status)
	}
}

func TestTC03_INPXCacheTracksCatalogSetAndFilesystemFallback(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "ordinary.fb2", fb2Fixture("Filesystem One", ""))
	alphaPath := filepath.Join(root, "alpha.inpx")
	writeCacheINPXCatalog(t, alphaPath, "alpha", "Alpha Author", "Alpha Cache Book")
	betaPath := filepath.Join(root, "beta.INPX")
	gammaPath := filepath.Join(root, "gamma.inpx")
	dir := newTestDirectory(t, root)
	ctx := context.Background()

	prepare := func(label string) []IndexProgress {
		t.Helper()
		var events []IndexProgress
		if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
			events = append(events, progress)
		}); err != nil {
			t.Fatalf("%s: PrepareWithProgress: %v", label, err)
		}
		return events
	}
	assertTitle := func(query string, want bool) {
		t.Helper()
		entries := searchCatalog(t, dir, query)
		if want && (len(entries) != 1 || entries[0].Metadata.Title != query) {
			t.Fatalf("search %q = %+v, want one entry", query, entries)
		}
		if !want && len(entries) != 0 {
			t.Fatalf("search %q = %+v, want no entries", query, entries)
		}
	}

	requireCacheBuildCompletion(t, prepare("initial catalog"), "initial catalog prepare")
	status := dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != 1 {
		t.Fatalf("initial status = %+v, want one-book INPX snapshot", status)
	}
	assertTitle("Alpha Cache Book", true)
	assertTitle("Filesystem One", false)

	writeCacheINPXCatalog(t, betaPath, "beta", "Beta Author", "Beta Cache Book")
	requireCacheBuildCompletion(t, prepare("add second catalog"), "add second catalog prepare")
	status = dir.Status()
	if !status.INPX || status.BookCount != 2 {
		t.Fatalf("status after add = %+v, want two-book INPX snapshot", status)
	}
	assertTitle("Alpha Cache Book", true)
	assertTitle("Beta Cache Book", true)

	betaBytes, err := os.ReadFile(betaPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(betaPath, gammaPath); err != nil {
		t.Fatal(err)
	}
	gammaBytes, err := os.ReadFile(gammaPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gammaBytes, betaBytes) {
		t.Fatal("renamed catalog bytes changed")
	}
	requireCacheBuildCompletion(t, prepare("rename second catalog"), "rename catalog prepare")
	status = dir.Status()
	if !status.INPX || status.BookCount != 2 {
		t.Fatalf("status after rename = %+v, want two-book INPX snapshot", status)
	}
	assertTitle("Alpha Cache Book", true)
	assertTitle("Beta Cache Book", true)

	if err := os.Remove(gammaPath); err != nil {
		t.Fatal(err)
	}
	requireCacheBuildCompletion(t, prepare("remove second catalog"), "remove second catalog prepare")
	status = dir.Status()
	if !status.INPX || status.BookCount != 1 {
		t.Fatalf("status after removing second catalog = %+v, want one-book INPX snapshot", status)
	}
	assertTitle("Alpha Cache Book", true)
	assertTitle("Beta Cache Book", false)

	if err := os.Remove(alphaPath); err != nil {
		t.Fatal(err)
	}
	if events := prepare("remove last catalog"); len(events) != 0 {
		t.Fatalf("filesystem fallback prepare events = %+v, want none", events)
	}
	status = dir.Status()
	if !status.Indexed || status.INPX || status.BookCount != 1 {
		t.Fatalf("filesystem status = %+v, want one-book non-INPX snapshot", status)
	}
	assertTitle("Filesystem One", true)
	assertTitle("Alpha Cache Book", false)

	writeLibraryFile(t, root, "ordinary.fb2", fb2Fixture("Filesystem Two", ""))
	if events := prepare("changed filesystem book"); len(events) != 0 {
		t.Fatalf("filesystem prepare after book change events = %+v, want none", events)
	}
	status = dir.Status()
	if !status.Indexed || status.INPX || status.BookCount != 1 {
		t.Fatalf("filesystem status after book change = %+v, want one-book non-INPX snapshot", status)
	}
	assertTitle("Filesystem Two", true)
	assertTitle("Filesystem One", false)
}

func TestTC04_INPXCacheWarningsAndPartialFingerprint(t *testing.T) {
	ctx := context.Background()

	t.Run("unchanged warning survives hit and fixed companion rebuilds", func(t *testing.T) {
		root := t.TempDir()
		goodPath := filepath.Join(root, "good.inpx")
		writeCacheINPXCatalog(t, goodPath, "good", "Good Author", "Good Catalog Title")
		brokenPath := filepath.Join(root, "broken.inpx")
		if err := os.WriteFile(brokenPath, []byte("not a zip catalog"), 0600); err != nil {
			t.Fatal(err)
		}

		dir := newTestDirectory(t, root)
		var initialEvents []IndexProgress
		if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
			initialEvents = append(initialEvents, progress)
		}); err != nil {
			t.Fatal(err)
		}
		requireCacheBuildCompletion(t, initialEvents, "initial warning prepare")
		status := dir.Status()
		if !status.Indexed || !status.INPX || status.BookCount != 1 || status.SkippedINPXFiles != 1 {
			t.Fatalf("initial status = %+v, want one-book INPX snapshot with one skipped file", status)
		}
		if entries := searchCatalog(t, dir, "Good Catalog Title"); len(entries) != 1 {
			t.Fatalf("good catalog search = %+v, want one entry", entries)
		}

		var hitEvents []IndexProgress
		if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
			hitEvents = append(hitEvents, progress)
		}); err != nil {
			t.Fatal(err)
		}
		if len(hitEvents) != 0 {
			t.Fatalf("unchanged warning hit events = %+v, want none", hitEvents)
		}
		if got := dir.Status(); got != status {
			t.Fatalf("unchanged warning hit status = %+v, want unchanged %+v", got, status)
		}

		writeCacheINPXCatalog(t, brokenPath, "fixed", "Fixed Author", "Fixed Companion Title")
		var fixEvents []IndexProgress
		if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
			fixEvents = append(fixEvents, progress)
		}); err != nil {
			t.Fatal(err)
		}
		requireCacheBuildCompletion(t, fixEvents, "fixed companion prepare")
		fixedStatus := dir.Status()
		if !fixedStatus.Indexed || !fixedStatus.INPX || fixedStatus.BookCount != 2 || fixedStatus.SkippedINPXFiles != 0 {
			t.Fatalf("fixed status = %+v, want two-book INPX snapshot without warnings", fixedStatus)
		}
		for _, title := range []string{"Good Catalog Title", "Fixed Companion Title"} {
			if entries := searchCatalog(t, dir, title); len(entries) != 1 || entries[0].Metadata.Title != title {
				t.Fatalf("search %q = %+v, want one entry", title, entries)
			}
		}
	})

	t.Run("companion removed during reading denies partial fingerprint", func(t *testing.T) {
		root := t.TempDir()
		writeCacheINPXCatalog(t, filepath.Join(root, "a-good.inpx"), "good", "Partial Author", "Partial Good Title")
		companionPath := filepath.Join(root, "z-companion.inpx")
		writeCacheINPXCatalog(t, companionPath, "companion", "Companion Author", "Restored Companion Title")
		originalCompanion, err := os.ReadFile(companionPath)
		if err != nil {
			t.Fatal(err)
		}

		dir := newTestDirectory(t, root)
		removed := false
		var removeErr error
		var firstEvents []IndexProgress
		if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
			firstEvents = append(firstEvents, progress)
			if !removed && progress.Stage == IndexReadingINPX && progress.Percent == 0 {
				removed = true
				removeErr = os.Remove(companionPath)
			}
		}); err != nil {
			t.Fatal(err)
		}
		if !removed {
			t.Fatalf("first events = %+v, want reading 0 callback to remove companion", firstEvents)
		}
		if removeErr != nil {
			t.Fatalf("remove companion during reading: %v", removeErr)
		}
		status := dir.Status()
		if !status.Indexed || !status.INPX || status.BookCount != 1 || status.SkippedINPXFiles != 1 {
			t.Fatalf("partial status = %+v, want one-book INPX snapshot with one skipped file", status)
		}
		if entries := searchCatalog(t, dir, "Partial Good Title"); len(entries) != 1 {
			t.Fatalf("partial good search = %+v, want one entry", entries)
		}
		if entries := searchCatalog(t, dir, "Restored Companion Title"); len(entries) != 0 {
			t.Fatalf("partial companion search = %+v, want no entries", entries)
		}

		if err := os.WriteFile(companionPath, originalCompanion, 0600); err != nil {
			t.Fatal(err)
		}
		var secondEvents []IndexProgress
		if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
			secondEvents = append(secondEvents, progress)
		}); err != nil {
			t.Fatal(err)
		}
		requireCacheBuildCompletion(t, secondEvents, "restored companion prepare")
		restoredStatus := dir.Status()
		if !restoredStatus.Indexed || !restoredStatus.INPX || restoredStatus.BookCount != 2 || restoredStatus.SkippedINPXFiles != 0 {
			t.Fatalf("restored status = %+v, want two-book INPX snapshot without warnings", restoredStatus)
		}
		for _, title := range []string{"Partial Good Title", "Restored Companion Title"} {
			if entries := searchCatalog(t, dir, title); len(entries) != 1 || entries[0].Metadata.Title != title {
				t.Fatalf("search %q = %+v, want one entry", title, entries)
			}
		}
	})
}

func TestTC05_INPXCacheFailurePreservesSnapshotAndMissingRoot(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	catalogPath := filepath.Join(root, "catalog.inpx")
	writeCacheINPXCatalog(t, catalogPath, "book", "Stable Author", "Stable Good Title")
	originalBytes, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Fatal(err)
	}

	dir := newTestDirectory(t, root)
	if err := dir.PrepareWithProgress(ctx, nil); err != nil {
		t.Fatal(err)
	}
	oldStatus := dir.Status()
	if !oldStatus.Indexed || !oldStatus.INPX || oldStatus.BookCount != 1 {
		t.Fatalf("initial status = %+v, want one-book INPX snapshot", oldStatus)
	}
	oldEntries := searchCatalog(t, dir, "Stable Good Title")
	if len(oldEntries) != 1 || oldEntries[0].Metadata.Title != "Stable Good Title" {
		t.Fatalf("initial search = %+v, want stable good entry", oldEntries)
	}

	if err := os.WriteFile(catalogPath, []byte("not a zip catalog"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := dir.PrepareWithProgress(ctx, nil); !errors.Is(err, ErrInvalidINPX) {
		t.Fatalf("PrepareWithProgress with invalid catalog = %v, want ErrInvalidINPX", err)
	}
	if got := dir.Status(); got != oldStatus {
		t.Fatalf("status after invalid replacement = %+v, want unchanged %+v", got, oldStatus)
	}
	if got := searchCatalog(t, dir, "Stable Good Title"); !reflect.DeepEqual(got, oldEntries) {
		t.Fatalf("search after invalid replacement = %+v, want unchanged %+v", got, oldEntries)
	}

	if err := os.WriteFile(catalogPath, originalBytes, 0600); err != nil {
		t.Fatal(err)
	}
	var events []IndexProgress
	if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
		events = append(events, progress)
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("restored byte hit events = %+v, want none", events)
	}
	if got := dir.Status(); got != oldStatus {
		t.Fatalf("status after restored hit = %+v, want unchanged %+v", got, oldStatus)
	}
	if got := searchCatalog(t, dir, "Stable Good Title"); !reflect.DeepEqual(got, oldEntries) {
		t.Fatalf("search after restored hit = %+v, want unchanged %+v", got, oldEntries)
	}

	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if err := dir.PrepareWithProgress(ctx, nil); err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("PrepareWithProgress with missing root = %v, want os.ErrNotExist", err)
	}
	if got := dir.Status(); got != oldStatus {
		t.Fatalf("status after missing root error = %+v, want unchanged %+v", got, oldStatus)
	}
}

func TestTC06_INPXCacheCancellationAndFreshPrepare(t *testing.T) {
	root := t.TempDir()
	catalogPath := filepath.Join(root, "catalog.inpx")
	writeCacheINPXCatalog(t, catalogPath, "book", "Cancel Author", "Old Title Stable")
	dir := newTestDirectory(t, root)
	ctx := context.Background()

	if err := dir.PrepareWithProgress(ctx, nil); err != nil {
		t.Fatal(err)
	}
	oldStatus := dir.Status()
	if !oldStatus.Indexed || !oldStatus.INPX || oldStatus.BookCount != 1 {
		t.Fatalf("initial status = %+v, want one-book INPX snapshot", oldStatus)
	}
	oldEntries := searchCatalog(t, dir, "Old Title Stable")
	if len(oldEntries) != 1 {
		t.Fatalf("initial search = %+v, want old title", oldEntries)
	}

	writeCacheINPXCatalog(t, catalogPath, "book", "Cancel Author", "New Title Changed")

	preCanceled, cancelPre := context.WithCancel(ctx)
	cancelPre()
	var preEvents []IndexProgress
	if err := dir.PrepareWithProgress(preCanceled, func(progress IndexProgress) {
		preEvents = append(preEvents, progress)
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled PrepareWithProgress error = %v, want context.Canceled", err)
	}
	if len(preEvents) != 0 {
		t.Fatalf("pre-canceled prepare events = %+v, want none", preEvents)
	}
	if got := dir.Status(); got != oldStatus {
		t.Fatalf("status after pre-canceled prepare = %+v, want unchanged %+v", got, oldStatus)
	}
	if got := searchCatalog(t, dir, "Old Title Stable"); !reflect.DeepEqual(got, oldEntries) {
		t.Fatalf("old search after pre-canceled prepare = %+v, want unchanged %+v", got, oldEntries)
	}
	if got := searchCatalog(t, dir, "New Title Changed"); len(got) != 0 {
		t.Fatalf("new search after pre-canceled prepare = %+v, want no entries", got)
	}

	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var events []IndexProgress
	sawBuildingZero := false
	err := dir.PrepareWithProgress(cancelCtx, func(progress IndexProgress) {
		events = append(events, progress)
		if !sawBuildingZero && progress.Stage == IndexBuilding && progress.Percent == 0 {
			sawBuildingZero = true
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("PrepareWithProgress canceled at building 0 error = %v, want context.Canceled", err)
	}
	if !sawBuildingZero {
		t.Fatalf("events = %+v, want a building 0 callback to cancel from", events)
	}
	reading, building := validateProgressEvents(t, events)
	if len(reading) == 0 || reading[len(reading)-1] != 100 {
		t.Fatalf("reading percentages = %v, want completion 100 before building", reading)
	}
	if len(building) == 0 || building[0] != 0 {
		t.Fatalf("building percentages = %v, want start 0", building)
	}
	for _, percent := range building {
		if percent == 100 {
			t.Fatalf("building percentages = %v, want no completion 100 after cancellation", building)
		}
	}
	if got := dir.Status(); got != oldStatus {
		t.Fatalf("status after canceled prepare = %+v, want unchanged %+v", got, oldStatus)
	}
	if got := searchCatalog(t, dir, "Old Title Stable"); !reflect.DeepEqual(got, oldEntries) {
		t.Fatalf("old search after canceled prepare = %+v, want unchanged %+v", got, oldEntries)
	}
	if got := searchCatalog(t, dir, "New Title Changed"); len(got) != 0 {
		t.Fatalf("new search after canceled prepare = %+v, want no entries", got)
	}

	var finalEvents []IndexProgress
	if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
		finalEvents = append(finalEvents, progress)
	}); err != nil {
		t.Fatal(err)
	}
	requireCacheBuildCompletion(t, finalEvents, "uncanceled prepare")
	if got := searchCatalog(t, dir, "Old Title Stable"); len(got) != 0 {
		t.Fatalf("old search after final prepare = %+v, want no entries", got)
	}
	entries := searchCatalog(t, dir, "New Title Changed")
	if len(entries) != 1 || entries[0].Metadata.Title != "New Title Changed" {
		t.Fatalf("new search after final prepare = %+v, want one entry", entries)
	}
	finalStatus := dir.Status()
	if !finalStatus.Indexed || !finalStatus.INPX || finalStatus.BookCount != 1 {
		t.Fatalf("final status = %+v, want one-book INPX snapshot", finalStatus)
	}
}

func TestTC07_ReindexRebuildsCachedINPXAndPrepareHits(t *testing.T) {
	root := t.TempDir()
	catalogPath := filepath.Join(root, "catalog.inpx")
	writeZipMembers(t, catalogPath,
		zipTestEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER")},
		zipTestEntry{name: "catalog.inp", data: tableText(
			inpxRow("Reindex Author", "Reindex First Title", "first", "fb2", ""),
			inpxRow("Reindex Author", "Reindex Second Title", "second", "fb2", ""),
		)},
	)
	dir := newTestDirectory(t, root)
	ctx := context.Background()

	var initialEvents []IndexProgress
	if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
		initialEvents = append(initialEvents, progress)
	}); err != nil {
		t.Fatal(err)
	}
	requireCacheBuildCompletion(t, initialEvents, "initial cacheable prepare")
	initialStatus := dir.Status()
	if !initialStatus.Indexed || !initialStatus.INPX || initialStatus.BookCount != 2 {
		t.Fatalf("initial status = %+v, want two-book INPX snapshot", initialStatus)
	}

	var reindexEvents []IndexProgress
	if err := dir.ReindexWithProgress(ctx, func(progress IndexProgress) {
		reindexEvents = append(reindexEvents, progress)
	}); err != nil {
		t.Fatal(err)
	}
	requireCacheBuildCompletion(t, reindexEvents, "ReindexWithProgress")
	reindexedStatus := dir.Status()
	if !reindexedStatus.Indexed || !reindexedStatus.INPX || reindexedStatus.BookCount != 2 {
		t.Fatalf("reindex status = %+v, want two-book INPX snapshot", reindexedStatus)
	}
	for _, title := range []string{"Reindex First Title", "Reindex Second Title"} {
		if entries := searchCatalog(t, dir, title); len(entries) != 1 || entries[0].Metadata.Title != title {
			t.Fatalf("search after reindex %q = %+v, want one entry", title, entries)
		}
	}

	var hitEvents []IndexProgress
	if err := dir.PrepareWithProgress(ctx, func(progress IndexProgress) {
		hitEvents = append(hitEvents, progress)
	}); err != nil {
		t.Fatal(err)
	}
	if len(hitEvents) != 0 {
		t.Fatalf("prepare after reindex events = %+v, want none on cache hit", hitEvents)
	}
	if got := dir.Status(); got != reindexedStatus {
		t.Fatalf("status after prepare hit = %+v, want unchanged %+v", got, reindexedStatus)
	}
	for _, title := range []string{"Reindex First Title", "Reindex Second Title"} {
		if entries := searchCatalog(t, dir, title); len(entries) != 1 || entries[0].Metadata.Title != title {
			t.Fatalf("search after prepare hit %q = %+v, want one entry", title, entries)
		}
	}
}
