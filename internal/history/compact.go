package history

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"

	"ader/internal/book"
)

const journalSizeLimit = 1_000_000

func compactJournal(file *os.File, size int64, pending event) error {
	entries, err := compactedEvents(io.NewSectionReader(file, 0, size), pending)
	if err != nil {
		return err
	}

	// Build the replacement beside the journal. Until the rename succeeds,
	// the previous journal remains intact.
	replacement, err := os.CreateTemp(filepath.Dir(file.Name()), ".history-*.jsonl")
	if err != nil {
		return err
	}
	defer os.Remove(replacement.Name())
	defer replacement.Close()

	buffer := bufio.NewWriter(replacement)
	encoder := json.NewEncoder(buffer)
	for _, entry := range entries {
		if err := encoder.Encode(entry.event); err != nil {
			return err
		}
	}
	if err := buffer.Flush(); err != nil {
		return err
	}
	if err := replacement.Sync(); err != nil {
		return err
	}
	if err := replacement.Close(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(replacement.Name(), file.Name())
}

type orderedEvent struct {
	event
	order int
}

func compactedEvents(input io.Reader, pending event) ([]orderedEvent, error) {
	opens := make(map[book.Location]orderedEvent)
	positions := make(map[string]orderedEvent)
	var theme, fileView orderedEvent
	favorites := make(map[string]orderedEvent)
	bookmarks := make(map[string]map[Bookmark]orderedEvent)
	order := 0
	remember := func(entry event) {
		order++
		current := orderedEvent{entry, order}
		switch entry.Type {
		case bookOpened:
			opens[book.Location{Path: entry.Path, Member: entry.Member}] = current
		case pageChanged:
			positions[entry.BookID] = current
		case themeChanged:
			theme = current
		case bookmarkAdded, bookmarkDeleted:
			latest := bookmarks[entry.BookID]
			if latest == nil {
				latest = make(map[Bookmark]orderedEvent)
				bookmarks[entry.BookID] = latest
			}
			// A replacement permanently removes every active intersecting range.
			// Preserve those removals even if the replacement is later deleted.
			if entry.Type == bookmarkAdded {
				for old, previous := range latest {
					if previous.Type == bookmarkAdded && old.overlaps(*entry.Bookmark) {
						previous.Type = bookmarkDeleted
						latest[old] = previous
					}
				}
			}
			latest[*entry.Bookmark] = current
		case favoriteAdded:
			favorites[filepath.Clean(entry.Path)] = current
		case favoriteRemoved:
			delete(favorites, filepath.Clean(entry.Path))
		case fileViewChanged:
			fileView = current
		}
	}
	if err := readEvents(input, remember); err != nil {
		return nil, err
	}
	if pending.valid() {
		remember(pending)
	}

	kept := make([]orderedEvent, 0, len(opens)+len(positions)+2)
	for _, favorite := range favorites {
		kept = append(kept, favorite)
	}
	for _, latest := range bookmarks {
		for _, entry := range latest {
			kept = append(kept, entry)
		}
	}
	for _, opened := range opens {
		kept = append(kept, opened)
		if position, ok := positions[opened.BookID]; ok {
			kept = append(kept, position)
			delete(positions, opened.BookID)
		}
	}
	if theme.order != 0 {
		kept = append(kept, theme)
	}
	if fileView.order != 0 {
		kept = append(kept, fileView)
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].order < kept[j].order })
	return kept, nil
}
