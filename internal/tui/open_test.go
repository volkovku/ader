package tui

import (
	"path/filepath"
	"testing"
)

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
