package history

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	favoriteAdded   = "favorite_added"
	favoriteRemoved = "favorite_removed"
)

type favoritePaths map[string]bool

func (paths favoritePaths) apply(e event) {
	switch e.Type {
	case favoriteAdded:
		paths[filepath.Clean(e.Path)] = true
	case favoriteRemoved:
		delete(paths, filepath.Clean(e.Path))
	}
}

func validFavorite(path string) bool {
	return filepath.IsAbs(path) && utf8.ValidString(path) && !strings.ContainsRune(path, 0)
}

// Favorites returns the saved directory paths in ascending order.
func Favorites() ([]string, error) {
	filename, err := historyPath()
	if err != nil {
		return nil, err
	}
	paths := make(favoritePaths)
	if err := readHistory(filename, paths.apply); err != nil {
		return nil, err
	}
	result := make([]string, 0, len(paths))
	for path := range paths {
		result = append(result, path)
	}
	sort.Strings(result)
	return result, nil
}

// AddFavorite reports whether a new directory was saved.
func AddFavorite(path string) (bool, error) {
	if !validFavorite(path) {
		return false, errors.New("invalid favorite directory path")
	}
	path = filepath.Clean(path)
	filename, err := historyPath()
	if err != nil {
		return false, err
	}
	added := false
	err = updateJournal(filename, func(file *os.File) error {
		paths := make(favoritePaths)
		if err := readEvents(file, paths.apply); err != nil {
			return err
		}
		if paths[path] {
			return nil
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("favorite must be a directory")
		}
		added = true
		return appendEvent(file, event{Type: favoriteAdded, Path: path})
	})
	return added && err == nil, err
}

// RemoveFavorite removes a saved path from the journal.
func RemoveFavorite(path string) error {
	if !validFavorite(path) {
		return errors.New("invalid favorite directory path")
	}
	return savePreference(event{Type: favoriteRemoved, Path: filepath.Clean(path)})
}
