// Package history records and replays reading sessions in a JSON Lines file.
package history

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/filelock"
)

const (
	bookOpened      = "book_opened"
	pageChanged     = "page_changed"
	themeChanged    = "theme_changed"
	fileViewChanged = "file_view_changed"
	bookmarkAdded   = "bookmark_added"
	bookmarkDeleted = "bookmark_deleted"
)

type event struct {
	Type            string    `json:"type"`
	BookID          string    `json:"book_id,omitempty"`
	Path            string    `json:"path,omitempty"`
	Member          string    `json:"member,omitempty"`
	Author          *string   `json:"author,omitempty"`
	Title           *string   `json:"title,omitempty"`
	Position        *int      `json:"position,omitempty"`
	PositionRow     int       `json:"position_row,omitempty"`
	ProgressPercent *float64  `json:"progress_percent,omitempty"`
	ThemeID         string    `json:"theme_id,omitempty"`
	ShowFilename    *bool     `json:"show_filename,omitempty"`
	Bookmark        *Bookmark `json:"bookmark,omitempty"`
}

// Position identifies a logical byte offset and a rendered row within that offset.
type Position struct {
	Offset int
	Row    int
}

// Session appends history for one book to the shared journal.
type Session struct {
	filename, bookID string
	mu               sync.Mutex
	closed           bool
}

// Startup contains the last book path and the reader's saved preferences.
type Startup struct {
	BookPath, ThemeID string
	BookMember        string
	ShowFilename      bool
}

func ReadStartup(availableThemes []string) (Startup, error) {
	filename, err := historyPath()
	if err != nil {
		return Startup{}, err
	}
	return readStartup(filename, availableThemes)
}

func readStartup(filename string, availableThemes []string) (Startup, error) {
	var state Startup
	err := readHistory(filename, func(entry event) {
		switch {
		case entry.Type == bookOpened:
			state.BookPath = entry.Path
			state.BookMember = entry.Member
		case entry.Type == themeChanged && slices.Contains(availableThemes, entry.ThemeID):
			state.ThemeID = entry.ThemeID
		case entry.Type == fileViewChanged:
			state.ShowFilename = *entry.ShowFilename
		}
	})
	return state, err
}

// SaveTheme records a confirmed theme selection independently of any book.
func SaveTheme(themeID string) error {
	return savePreference(event{Type: themeChanged, ThemeID: themeID})
}

// SaveFileView records the file browser's display mode.
func SaveFileView(showFilename bool) error {
	return savePreference(event{Type: fileViewChanged, ShowFilename: &showFilename})
}

func savePreference(entry event) error {
	filename, err := historyPath()
	if err != nil {
		return err
	}
	return recordEvent(filename, entry)
}

func recordEvent(filename string, entry event) error {
	return updateJournal(filename, func(file *os.File) error {
		return appendEvent(file, entry)
	})
}

// RecentBook describes a book and its last recorded progress.
type RecentBook struct {
	Path, Author, Title string
	Member              string
	ProgressPercent     *float64
}

// Recents returns distinct books in reverse order of opening.
func Recents() ([]RecentBook, error) {
	filename, err := historyPath()
	if err != nil {
		return nil, err
	}
	return recentBooks(filename)
}

func recentBooks(filename string) ([]RecentBook, error) {
	type opening struct {
		event
		order int
	}
	opens := make(map[book.Location]opening)
	progress := make(map[string]*float64)
	order := 0
	zero := 0.0
	err := readHistory(filename, func(entry event) {
		switch entry.Type {
		case bookOpened:
			location := book.Location{Path: entry.Path, Member: entry.Member}
			opens[location] = opening{entry, order}
			order++
		case pageChanged:
			if *entry.Position == 0 && entry.ProgressPercent == nil {
				progress[entry.BookID] = &zero
			} else {
				progress[entry.BookID] = entry.ProgressPercent
			}
		}
	})
	if err != nil {
		return nil, err
	}
	ordered := make([]opening, 0, len(opens))
	for _, opened := range opens {
		ordered = append(ordered, opened)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].order > ordered[j].order })
	recents := make([]RecentBook, 0, len(ordered))
	for _, opened := range ordered {
		recent := RecentBook{Path: opened.Path, Member: opened.Member}
		if opened.Author != nil {
			recent.Author = *opened.Author
		}
		if opened.Title != nil {
			recent.Title = *opened.Title
		}
		percent, found := progress[opened.BookID]
		if !found {
			percent = &zero
		}
		recent.ProgressPercent = percent
		recents = append(recents, recent)
	}
	return recents, nil
}

func readHistory(filename string, visit func(event)) error {
	lock, err := lockJournal(filename)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Close()

	file, err := os.Open(filename)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open reading history: %w", err)
	}
	defer file.Close()
	if err := readEvents(file, visit); err != nil {
		return fmt.Errorf("read history %q: %w", filename, err)
	}
	return nil
}

// OpenBook records a successful book open and returns the last saved position.
func OpenBook(location book.Location, author, title string) (*Session, Position, error) {
	filename, err := historyPath()
	if err != nil {
		return nil, Position{}, err
	}
	return openBook(filename, location, author, title)
}

func historyPath() (string, error) {
	var base string
	switch runtime.GOOS {
	case "windows":
		base = os.Getenv("LOCALAPPDATA")
	case "darwin":
	default:
		base = os.Getenv("XDG_STATE_HOME")
	}
	if filepath.IsAbs(base) {
		return filepath.Join(base, "ader", "history.jsonl"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate reading history: %w", err)
	}
	switch runtime.GOOS {
	case "windows":
		base = filepath.Join(home, "AppData", "Local")
	case "darwin":
		base = filepath.Join(home, "Library", "Application Support")
	default:
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "ader", "history.jsonl"), nil
}

func openBook(filename string, location book.Location, author, title string) (*Session, Position, error) {
	path, err := filepath.Abs(location.Path)
	if err != nil {
		return nil, Position{}, fmt.Errorf("resolve book path for history: %w", err)
	}
	location.Path = path
	var bookID string
	var position Position
	err = updateJournal(filename, func(file *os.File) error {
		var err error
		bookID, position, err = replay(file, location)
		if err != nil {
			return fmt.Errorf("read history %q: %w", filename, err)
		}
		if bookID == "" {
			key := path
			if location.Member != "" {
				key = path + "\x00" + location.Member
			}
			bookID = fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
		}
		return appendEvent(file, event{
			Type: bookOpened, BookID: bookID, Path: path, Member: location.Member, Author: &author, Title: &title,
		})
	})
	if err != nil {
		return nil, Position{}, err
	}
	return &Session{filename: filename, bookID: bookID}, position, nil
}

func updateJournal(filename string, update func(*os.File) error) error {
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return fmt.Errorf("create reading history directory: %w", err)
	}
	lock, err := lockJournal(filename)
	if err != nil {
		return err
	}
	defer lock.Close()
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return fmt.Errorf("open reading history: %w", err)
	}
	defer file.Close()
	return update(file)
}

// Lock a separate file so the lock survives replacing the journal.
func lockJournal(filename string) (*os.File, error) {
	lock, err := os.OpenFile(filename+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open reading history lock: %w", err)
	}
	if err := filelock.Exclusive(lock); err != nil {
		lock.Close()
		return nil, fmt.Errorf("lock reading history: %w", err)
	}
	return lock, nil
}

func replay(file *os.File, location book.Location) (string, Position, error) {
	var bookID string
	positions := make(map[string]Position)
	err := readEvents(file, func(entry event) {
		switch {
		case entry.Type == bookOpened && entry.Path == location.Path && entry.Member == location.Member:
			bookID = entry.BookID
		case entry.Type == pageChanged:
			positions[entry.BookID] = Position{Offset: *entry.Position, Row: entry.PositionRow}
		}
	})
	return bookID, positions[bookID], err
}

func readEvents(file io.Reader, visit func(event)) error {
	lines := bufio.NewReader(file)
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return err
		}
		var entry event
		if utf8.Valid(line) && json.Unmarshal(line, &entry) == nil && entry.valid() {
			visit(entry)
		}
		if err == io.EOF {
			return nil
		}
	}
}

func (e event) valid() bool {
	switch e.Type {
	case bookOpened:
		return strings.TrimSpace(e.BookID) != "" && filepath.IsAbs(e.Path)
	case pageChanged:
		percent := e.ProgressPercent
		return strings.TrimSpace(e.BookID) != "" && e.Position != nil && *e.Position >= 0 && e.PositionRow >= 0 &&
			(percent == nil || (*percent >= 0 && *percent <= 100))
	case themeChanged:
		return strings.TrimSpace(e.ThemeID) != ""
	case bookmarkAdded, bookmarkDeleted:
		return strings.TrimSpace(e.BookID) != "" && e.Bookmark != nil && e.Bookmark.valid()
	case favoriteAdded, favoriteRemoved:
		return validFavorite(e.Path)
	case fileViewChanged:
		return e.ShowFilename != nil
	}
	return false
}

// SavePosition records the reading position and its corresponding completion percentage.
func (s *Session) SavePosition(position Position, progressPercent float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return os.ErrClosed
	}
	return recordEvent(s.filename, event{
		Type: pageChanged, BookID: s.bookID, Position: &position.Offset, PositionRow: position.Row, ProgressPercent: &progressPercent,
	})
}

func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return os.ErrClosed
	}
	s.closed = true
	return nil
}

func appendEvent(file *os.File, entry event) error {
	if err := writeEvent(file, entry); err != nil {
		return fmt.Errorf("append to history %q: %w", file.Name(), err)
	}
	return nil
}

func writeEvent(file *os.File, entry event) error {
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() > 0 {
		var last [1]byte
		if _, err := file.ReadAt(last[:], info.Size()-1); err != nil {
			return err
		}
		// Isolate a previous interrupted write so the next event stays readable.
		if last[0] != '\n' {
			data = append([]byte{'\n'}, data...)
		}
	}
	if info.Size()+int64(len(data))+1 > journalSizeLimit {
		return compactJournal(file, info.Size(), entry)
	}
	written, err := file.Write(append(data, '\n'))
	if err != nil && written > 0 {
		// A complete JSON object without the final newline is still readable.
		// Restore the original boundary while holding the journal lock.
		return errors.Join(err, file.Truncate(info.Size()))
	}
	return err
}
