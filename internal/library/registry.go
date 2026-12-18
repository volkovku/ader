package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"unicode/utf8"

	"ader/internal/filelock"
)

type RegistryEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type Registry struct {
	filename string
}

var ErrLibraryAlreadyRegistered = errors.New("library already registered")
var ErrLibraryNotRegistered = errors.New("library not registered")
var ErrInvalidRegistryFile = errors.New("invalid library registry file")
var ErrInvalidLibraryName = errors.New("invalid library name")

func NewRegistry() (*Registry, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("locate library registry: %w", err)
	}
	return NewRegistryAt(filepath.Join(config, "ader", "libraries.json"))
}

func NewRegistryAt(filename string) (*Registry, error) {
	if filename == "" {
		return nil, fmt.Errorf("%w: empty filename", ErrInvalidRegistryFile)
	}
	absolute, err := filepath.Abs(filename)
	if err != nil {
		return nil, fmt.Errorf("resolve library registry filename %q: %w", filename, err)
	}
	return &Registry{filename: absolute}, nil
}

func (registry *Registry) Add(ctx context.Context, path, name string) error {
	return registry.update(ctx, path, name, func(entries []RegistryEntry, path string, index int) ([]RegistryEntry, error) {
		if index >= 0 {
			return nil, fmt.Errorf("%w: %q", ErrLibraryAlreadyRegistered, path)
		}
		return append(entries, RegistryEntry{Name: name, Path: path}), nil
	})
}

func (registry *Registry) Remove(ctx context.Context, path string) error {
	return registry.update(ctx, path, "", func(entries []RegistryEntry, path string, index int) ([]RegistryEntry, error) {
		if index < 0 {
			return nil, fmt.Errorf("%w: %q", ErrLibraryNotRegistered, path)
		}
		return slices.Delete(entries, index, index+1), nil
	})
}

func (registry *Registry) Rename(ctx context.Context, path, name string) error {
	return registry.update(ctx, path, name, func(entries []RegistryEntry, path string, index int) ([]RegistryEntry, error) {
		if index < 0 {
			return nil, fmt.Errorf("%w: %q", ErrLibraryNotRegistered, path)
		}
		entries[index].Name = name
		return entries, nil
	})
}

func (registry *Registry) List(ctx context.Context) ([]RegistryEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := registry.read()
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	return entries, err
}

func (registry *Registry) update(ctx context.Context, path, name string, change func([]RegistryEntry, string, int) ([]RegistryEntry, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if path == "" || !utf8.ValidString(path) {
		return fmt.Errorf("%w: %q", ErrInvalidDirectory, path)
	}
	key, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve library path %q: %w", path, err)
	}
	if !utf8.ValidString(key) {
		return fmt.Errorf("%w: %q", ErrInvalidDirectory, key)
	}
	if !utf8.ValidString(name) {
		return ErrInvalidLibraryName
	}

	if err := os.MkdirAll(filepath.Dir(registry.filename), 0700); err != nil {
		return fmt.Errorf("create library registry directory: %w", err)
	}
	lock, err := os.OpenFile(registry.filename+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("open library registry lock: %w", err)
	}
	defer lock.Close()
	if err := filelock.Exclusive(lock); err != nil {
		return fmt.Errorf("lock library registry: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := registry.read()
	if contextErr := ctx.Err(); contextErr != nil {
		return contextErr
	}
	if err != nil {
		return err
	}

	index := slices.IndexFunc(entries, func(entry RegistryEntry) bool {
		return entry.Path == key
	})
	entries, err = change(entries, key, index)
	if err != nil {
		return err
	}
	return registry.publish(ctx, entries)
}

func (registry *Registry) read() ([]RegistryEntry, error) {
	data, err := os.ReadFile(registry.filename)
	if errors.Is(err, os.ErrNotExist) && (runtime.GOOS != "windows" || registry.hasDirectoryAncestor()) {
		return []RegistryEntry{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read library registry: %w", err)
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%w: %q contains invalid UTF-8", ErrInvalidRegistryFile, registry.filename)
	}

	var records []map[string]json.RawMessage
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, fmt.Errorf("%w: decode %q: %w", ErrInvalidRegistryFile, registry.filename, err)
	}
	if records == nil {
		return nil, fmt.Errorf("%w: %q must contain an array", ErrInvalidRegistryFile, registry.filename)
	}
	entries := make([]RegistryEntry, 0, len(records))
	paths := make(map[string]struct{}, len(records))
	for index, record := range records {
		var entry RegistryEntry
		path := record["path"]
		if !decodeRegistryString(path, &entry.Path) || !filepath.IsAbs(entry.Path) || filepath.Clean(entry.Path) != entry.Path {
			return nil, fmt.Errorf("%w: %q entry %d has an invalid path", ErrInvalidRegistryFile, registry.filename, index+1)
		}
		if name, ok := record["name"]; ok && !decodeRegistryString(name, &entry.Name) {
			return nil, fmt.Errorf("%w: %q entry %d has an invalid name", ErrInvalidRegistryFile, registry.filename, index+1)
		}
		if _, exists := paths[entry.Path]; exists {
			return nil, fmt.Errorf("%w: %q contains duplicate path %q", ErrInvalidRegistryFile, registry.filename, entry.Path)
		}
		paths[entry.Path] = struct{}{}
		entries = append(entries, entry)
	}
	return entries, nil
}

// Windows can report a missing path when a parent component is a regular file.
func (registry *Registry) hasDirectoryAncestor() bool {
	for dir := filepath.Dir(registry.filename); ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err == nil {
			return info.IsDir()
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(dir) == dir {
			return false
		}
	}
}

func decodeRegistryString(raw json.RawMessage, value *string) bool {
	return len(raw) > 0 && !bytes.Equal(raw, []byte("null")) && json.Unmarshal(raw, value) == nil
}

func (registry *Registry) publish(ctx context.Context, entries []RegistryEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("encode library registry: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(registry.filename), ".libraries-*.json")
	if err != nil {
		return fmt.Errorf("create temporary library registry: %w", err)
	}
	defer os.Remove(file.Name())
	defer file.Close()

	if _, err := file.Write(data); err != nil {
		return fmt.Errorf("write temporary library registry: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync temporary library registry: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close temporary library registry: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), registry.filename); err != nil {
		return fmt.Errorf("replace library registry: %w", err)
	}
	return nil
}
