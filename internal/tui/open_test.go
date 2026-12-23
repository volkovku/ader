package tui

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/library"
)

func TestBookDialogTabs(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		hasRecents, hasLibraries bool
		loaded                   bool
		want                     []BookTab
	}{
		{"files only", false, false, false, []BookTab{FilesTab}},
		{"recents", true, false, false, []BookTab{RecentsTab, FilesTab}},
		{"libraries", false, true, false, []BookTab{FilesTab, LibrariesTab}},
		{"loaded with recents and libraries", true, true, true, []BookTab{RecentsTab, FilesTab, LibrariesTab}},
		{"loaded without extras", false, false, true, []BookTab{FilesTab}},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			for _, key := range []string{"XDG_STATE_HOME", "XDG_CONFIG_HOME", "HOME", "LOCALAPPDATA", "USERPROFILE"} {
				t.Setenv(key, home)
			}
			dir := t.TempDir()
			if tc.hasRecents {
				session, _, err := history.OpenBook(book.Location{Path: filepath.Join(dir, "recent.fb2")}, "Author", "Recent")
				if err != nil {
					t.Fatalf("record recent book: %v", err)
				}
				if err := session.Close(); err != nil {
					t.Fatalf("close history session: %v", err)
				}
			}
			var entries []library.RegistryEntry
			if tc.hasLibraries {
				entries = []library.RegistryEntry{{Name: "Fixture", Path: filepath.Join(dir, "library")}}
			}
			r := AppPresenter{Reader: Reader{Loaded: tc.loaded},
				workingDir: dir,

				opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Registry: libraryRegistryStub{list: func(context.Context) ([]library.RegistryEntry, error) {
					return entries, nil
				}}},
				},
			}
			if err := terminalForTest(&r).showBookDialog(nil, nil); err != nil {
				t.Fatalf("showBookDialog: %v", err)
			}
			tabs := r.opener.Tabs
			if !slices.Equal(tabs, tc.want) {
				t.Fatalf("tabs with recents=%t, libraries=%t, loaded=%t: got %v, want %v",
					tc.hasRecents, tc.hasLibraries, tc.loaded, tabs, tc.want)
			}
			if r.opener.Tab != tabs[0] {
				t.Fatalf("opened tab = %v, want first tab %v", r.opener.Tab, tabs[0])
			}
			r.opener.SwitchTab(-1)
			if last := tabs[len(tabs)-1]; r.opener.Tab != last {
				t.Fatalf("moving left from %v selected %v, want %v", tabs[0], r.opener.Tab, last)
			}
			r.opener.SwitchTab(1)
			if r.opener.Tab != tabs[0] {
				t.Fatalf("moving right from last tab selected %v, want %v", r.opener.Tab, tabs[0])
			}
		})
	}
}

func TestInitialBrowseDir(t *testing.T) {
	working := t.TempDir()
	library := filepath.Join(working, "library")
	r := AppPresenter{workingDir: working}
	if got := r.initialBrowseDir(); got != working {
		t.Fatalf("empty reader opens %q, want %q", got, working)
	}
	r.bookPath = filepath.Join(library, "book.fb2")
	if got := r.initialBrowseDir(); got != library {
		t.Fatalf("reader with a book opens %q, want %q", got, library)
	}
	r.startDir = filepath.Join(working, "configured")
	if got := r.initialBrowseDir(); got != r.startDir {
		t.Fatalf("configured reader opens %q, want %q", got, r.startDir)
	}
}
