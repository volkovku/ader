package library

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"ader/internal/filelock"
)

func TestTC01_RegistryPersistsLibrariesAndListsMissingFile(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "config")
	filename := filepath.Join(parent, "libraries.json")
	registry := openTestRegistry(t, filename)
	assertRegistryPathMissing(t, parent)
	assertRegistryEntries(t, registry)
	assertRegistryPathMissing(t, parent)

	first := filepath.Join(root, "first")
	second := filepath.Join(root, "second")
	addTestRegistryEntry(t, registry, first, "Library")
	addTestRegistryEntry(t, registry, second, "Library")
	assertRegistryPathMissing(t, first)
	assertRegistryPathMissing(t, second)
	want := []RegistryEntry{{Path: first, Name: "Library"}, {Path: second, Name: "Library"}}
	assertRegistryEntries(t, openTestRegistry(t, filename), want...)

	data := readTestRegistryFile(t, filename)
	var entries []RegistryEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatalf("registry file %q is not a JSON array: %v", data, err)
	}
	assertRegistryEntrySet(t, entries, want)

	files, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Name() != "libraries.json" || files[1].Name() != "libraries.json.lock" {
		t.Errorf("configuration files = %v, want the registry and its lock file", files)
	}
}

func TestTC02_RegistryDefaultLocationPersistsBlankName(t *testing.T) {
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("home", root)
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(config, "ader")
	filename := filepath.Join(parent, "libraries.json")

	registry, err := NewRegistry()
	if err != nil {
		t.Fatalf("NewRegistry() failed: %v", err)
	}
	assertRegistryPathMissing(t, parent)
	path := filepath.Join(root, "books")
	addTestRegistryEntry(t, registry, path, "")
	assertRegistryEntries(t, registry, RegistryEntry{Path: path})

	var records []map[string]json.RawMessage
	if err := json.Unmarshal(readTestRegistryFile(t, filename), &records); err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || string(records[0]["name"]) != `""` {
		t.Errorf("JSON records = %s, want one record with an explicit empty name", readTestRegistryFile(t, filename))
	}
}

func TestTC03_RegistryUsesCleanAbsolutePathAsKey(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "libraries.json")
	registry := openTestRegistry(t, filename)
	separator := string(filepath.Separator)
	relative := "registry-test" + separator + "unused" + separator + ".." + separator + "books"
	absolute, err := filepath.Abs(filepath.Join("registry-test", "books"))
	if err != nil {
		t.Fatal(err)
	}
	addTestRegistryEntry(t, registry, relative, "First")
	assertRegistryError(t, registry.Add(context.Background(), absolute, "Second"), ErrLibraryAlreadyRegistered)
	assertRegistryEntries(t, openTestRegistry(t, filename), RegistryEntry{Path: absolute, Name: "First"})
}

func TestTC04_RegistryRenamesVerbatimAndRemovesOnlyRecords(t *testing.T) {
	root := t.TempDir()
	filename := filepath.Join(root, "config", "libraries.json")
	registry := openTestRegistry(t, filename)
	first := filepath.Join(root, "first")
	second := filepath.Join(root, "second")
	if err := os.Mkdir(first, 0700); err != nil {
		t.Fatal(err)
	}
	book := filepath.Join(first, "book.txt")
	bookContents := []byte("Book contents")
	if err := os.WriteFile(book, bookContents, 0600); err != nil {
		t.Fatal(err)
	}

	addTestRegistryEntry(t, registry, first, "First")
	addTestRegistryEntry(t, registry, second, "Second")
	ctx := context.Background()
	for _, name := range []string{"  new name  ", ""} {
		if err := registry.Rename(ctx, first, name); err != nil {
			t.Fatalf("Rename(%q, %q) failed: %v", first, name, err)
		}
		assertRegistryEntries(t, openTestRegistry(t, filename),
			RegistryEntry{Path: first, Name: name},
			RegistryEntry{Path: second, Name: "Second"},
		)
	}

	if err := registry.Remove(ctx, first); err != nil {
		t.Fatalf("Remove(%q) failed: %v", first, err)
	}
	assertRegistryEntries(t, registry, RegistryEntry{Path: second, Name: "Second"})
	if err := registry.Remove(ctx, second); err != nil {
		t.Fatalf("Remove(%q) failed: %v", second, err)
	}
	assertRegistryEntries(t, registry)
	if data := readTestRegistryFile(t, filename); string(bytes.TrimSpace(data)) != "[]" {
		t.Errorf("empty registry file = %q, want []", data)
	}
	if got := readTestRegistryFile(t, book); !bytes.Equal(got, bookContents) {
		t.Errorf("book contents = %q, want %q", got, bookContents)
	}
}

func TestTC05_RegistryRejectsInvalidInputsAndUnknownPaths(t *testing.T) {
	root := t.TempDir()
	filename := filepath.Join(root, "libraries.json")
	registry := openTestRegistry(t, filename)
	path := filepath.Join(root, "unknown")
	invalidUTF8 := string([]byte{0xff})
	ctx := context.Background()

	assertRegistryError(t, registry.Remove(ctx, path), ErrLibraryNotRegistered)
	assertRegistryError(t, registry.Rename(ctx, path, "Valid"), ErrLibraryNotRegistered)
	assertRegistryError(t, registry.Add(ctx, "", "Valid"), ErrInvalidDirectory)
	assertRegistryError(t, registry.Add(ctx, invalidUTF8, "Valid"), ErrInvalidDirectory)
	assertRegistryError(t, registry.Add(ctx, path, invalidUTF8), ErrInvalidLibraryName)
	assertRegistryError(t, registry.Rename(ctx, path, invalidUTF8), ErrInvalidLibraryName)
	_, err := NewRegistryAt("")
	assertRegistryError(t, err, ErrInvalidRegistryFile)
	assertRegistryPathMissing(t, filename)
}

func TestTC06_RegistryRejectsInvalidFilesAndAcceptsOmittedName(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "books")
	quotedPath, err := json.Marshal(path)
	if err != nil {
		t.Fatal(err)
	}
	unclean := path + string(filepath.Separator) + "."
	quotedUnclean, err := json.Marshal(unclean)
	if err != nil {
		t.Fatal(err)
	}
	validRecord := fmt.Sprintf(`{"path":%s}`, quotedPath)
	cases := []struct {
		name string
		data string
	}{
		{name: "malformed JSON", data: "["},
		{name: "multiple arrays", data: "[][]"},
		{name: "trailing garbage", data: "[]oops"},
		{name: "duplicate paths", data: fmt.Sprintf("[%s,%s]", validRecord, validRecord)},
		{name: "relative path", data: `[{"path":"books"}]`},
		{name: "unclean path", data: fmt.Sprintf(`[{"path":%s}]`, quotedUnclean)},
		{name: "null root", data: "null"},
		{name: "non-object record", data: "[null]"},
		{name: "numeric path", data: `[{"path":12}]`},
		{name: "null name", data: fmt.Sprintf(`[{"path":%s,"name":null}]`, quotedPath)},
	}
	filename := filepath.Join(root, "libraries.json")
	registry := openTestRegistry(t, filename)
	ctx := context.Background()
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if err := os.WriteFile(filename, []byte(test.data), 0600); err != nil {
				t.Fatal(err)
			}
			entries, err := registry.List(ctx)
			assertRegistryError(t, err, ErrInvalidRegistryFile)
			if entries != nil {
				t.Errorf("List() entries = %+v, want nil", entries)
			}
			assertRegistryError(t, registry.Add(ctx, filepath.Join(root, "new"), "New"), ErrInvalidRegistryFile)
			if got := readTestRegistryFile(t, filename); string(got) != test.data {
				t.Errorf("file after failed Add() = %q, want %q", got, test.data)
			}
		})
	}

	if err := os.WriteFile(filename, []byte("["+validRecord+"]"), 0600); err != nil {
		t.Fatal(err)
	}
	assertRegistryEntries(t, registry, RegistryEntry{Path: path})
}

func TestTC07_RegistryPropagatesFilesystemErrorsAndCancellation(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "regular-file")
	if err := os.WriteFile(parent, nil, 0600); err != nil {
		t.Fatal(err)
	}
	invalid := filepath.Join(parent, "libraries.json")
	_, readError := os.ReadFile(invalid)
	mkdirError := os.MkdirAll(parent, 0700)
	registry := openTestRegistry(t, invalid)
	path := filepath.Join(root, "books")

	entries, err := registry.List(context.Background())
	assertRegistryFilesystemError(t, err, readError)
	if entries != nil {
		t.Errorf("List() entries = %+v, want nil", entries)
	}
	assertRegistryFilesystemError(t, registry.Add(context.Background(), path, ""), mkdirError)

	filename := filepath.Join(root, "libraries.json")
	registry = openTestRegistry(t, filename)
	addTestRegistryEntry(t, registry, path, "Books")
	original := readTestRegistryFile(t, filename)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	entries, err = registry.List(ctx)
	assertRegistryError(t, err, context.Canceled)
	if entries != nil {
		t.Errorf("canceled List() entries = %+v, want nil", entries)
	}
	assertRegistryError(t, registry.Add(ctx, "", ""), context.Canceled)
	assertRegistryError(t, registry.Remove(ctx, path), context.Canceled)
	assertRegistryError(t, registry.Rename(ctx, path, "Changed"), context.Canceled)
	if got := readTestRegistryFile(t, filename); !bytes.Equal(got, original) {
		t.Errorf("file after canceled operations = %q, want %q", got, original)
	}

	t.Run("cancel before publication", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var observedTemporaryFile bool
		publicationContext := registryContextCheck{
			Context: ctx,
			check: func() {
				files, err := os.ReadDir(root)
				if err != nil {
					t.Fatal(err)
				}
				for _, file := range files {
					switch file.Name() {
					case "regular-file", "libraries.json", "libraries.json.lock":
					default:
						observedTemporaryFile = true
						cancel()
					}
				}
			},
		}
		assertRegistryError(t, registry.Rename(publicationContext, path, "Canceled rename"), context.Canceled)
		if !observedTemporaryFile {
			t.Error("context was never checked while the temporary file existed")
		}
		if got := readTestRegistryFile(t, filename); !bytes.Equal(got, original) {
			t.Errorf("file after canceled publication = %q, want %q", got, original)
		}
		files, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 3 {
			t.Errorf("expected only the original files after cancellation, got %v", files)
		}
	})
}

type registryContextCheck struct {
	context.Context
	check func()
}

func (ctx registryContextCheck) Err() error {
	ctx.check()
	return ctx.Context.Err()
}

func TestTC08_RegistrySerializesSharedWritesAndReturnsOwnedEntries(t *testing.T) {
	if filename := os.Getenv(registryChildFilenameEnv); filename != "" {
		t.Run("cross-process", func(t *testing.T) {
			registry := openTestRegistry(t, filename)
			ctx := registryContextCheck{
				Context: context.Background(),
				check:   sync.OnceFunc(func() { fmt.Println("ready") }),
			}
			if err := registry.Add(ctx, filepath.Join(filepath.Dir(filename), "child"), "Child"); err != nil {
				t.Fatal(err)
			}
		})
		return
	}

	root := t.TempDir()
	filename := filepath.Join(root, "config", "libraries.json")
	registries := []*Registry{openTestRegistry(t, filename), openTestRegistry(t, filename)}
	shared := RegistryEntry{Path: filepath.Join(root, "shared"), Name: "Shared"}
	const distinctWrites = 12
	const sharedWrites = 4
	type result struct {
		entry RegistryEntry
		err   error
	}

	want := []RegistryEntry{shared}
	results := make(chan result, distinctWrites+sharedWrites)
	start := make(chan struct{})
	for i := 0; i < distinctWrites+sharedWrites; i++ {
		registry := registries[i%len(registries)]
		entry := shared
		if i < distinctWrites {
			entry = RegistryEntry{Path: filepath.Join(root, fmt.Sprintf("books-%d", i)), Name: "Books"}
			want = append(want, entry)
		}
		go func(registry *Registry, entry RegistryEntry) {
			<-start
			results <- result{entry, registry.Add(context.Background(), entry.Path, entry.Name)}
		}(registry, entry)
	}
	close(start)

	sharedSuccesses := 0
	for i := 0; i < cap(results); i++ {
		result := <-results
		if result.entry == shared {
			if result.err == nil {
				sharedSuccesses++
			} else if !errors.Is(result.err, ErrLibraryAlreadyRegistered) {
				t.Errorf("overlapping Add() error = %v, want %v", result.err, ErrLibraryAlreadyRegistered)
			}
		} else if result.err != nil {
			t.Errorf("Add(%q) failed: %v", result.entry.Path, result.err)
		}
	}
	if sharedSuccesses != 1 {
		t.Errorf("successful overlapping calls = %d, want 1", sharedSuccesses)
	}
	for _, registry := range registries {
		assertRegistryEntries(t, registry, want...)
	}
	entries, err := registries[0].List(context.Background())
	if err != nil || len(entries) == 0 {
		t.Fatalf("List() = %+v, %v, want nonempty entries", entries, err)
	}
	entries[0] = RegistryEntry{}
	assertRegistryEntries(t, registries[0], want...)

	t.Run("cross-process", testRegistryCrossProcess)
}

const registryChildFilenameEnv = "ADER_TEST_LIBRARY_REGISTRY_CHILD_FILENAME"

func testRegistryCrossProcess(t *testing.T) {
	root := t.TempDir()
	filename := filepath.Join(root, "libraries.json")
	registry := openTestRegistry(t, filename)
	lock, err := os.OpenFile(filename+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := filelock.Exclusive(lock); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTC08_RegistrySerializesSharedWritesAndReturnsOwnedEntries$/^cross-process$")
	command.Env = append(os.Environ(), registryChildFilenameEnv+"="+filename)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	ready := make(chan string, 1)
	type childResult struct {
		output []byte
		err    error
	}
	finished := make(chan childResult, 1)
	go func() {
		defer close(finished)
		reader := bufio.NewReader(stdout)
		line, _ := reader.ReadString('\n')
		ready <- line
		output, _ := io.ReadAll(reader)
		finished <- childResult{append([]byte(line), output...), command.Wait()}
	}()
	defer func() {
		cancel()
		for range finished {
		}
	}()

	if line := <-ready; line != "ready\n" {
		t.Errorf("child readiness = %q, want ready", line)
	}
	select {
	case result := <-finished:
		t.Fatalf("child finished under the parent lock: %v\n%s%s", result.err, result.output, stderr.Bytes())
	case <-time.After(150 * time.Millisecond):
	}
	assertRegistryPathMissing(t, filename)

	parentEntry := RegistryEntry{Path: filepath.Join(root, "parent"), Name: "Parent"}
	data, err := json.Marshal([]RegistryEntry{parentEntry})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	result := <-finished
	if result.err != nil {
		t.Fatalf("child did not finish after lock release: %v\n%s%s", result.err, result.output, stderr.Bytes())
	}
	assertRegistryEntries(t, registry, parentEntry, RegistryEntry{Path: filepath.Join(root, "child"), Name: "Child"})
}

func openTestRegistry(t *testing.T, filename string) *Registry {
	t.Helper()
	registry, err := NewRegistryAt(filename)
	if err != nil {
		t.Fatalf("NewRegistryAt(%q) failed: %v", filename, err)
	}
	return registry
}

func addTestRegistryEntry(t *testing.T, registry *Registry, path, name string) {
	t.Helper()
	if err := registry.Add(context.Background(), path, name); err != nil {
		t.Fatalf("Add(%q, %q) failed: %v", path, name, err)
	}
}

func assertRegistryEntries(t *testing.T, registry *Registry, want ...RegistryEntry) {
	t.Helper()
	entries, err := registry.List(context.Background())
	if err != nil {
		t.Fatalf("List() failed: %v", err)
	}
	assertRegistryEntrySet(t, entries, want)
}

func assertRegistryEntrySet(t *testing.T, entries, want []RegistryEntry) {
	t.Helper()
	gotCounts := make(map[RegistryEntry]int)
	for _, entry := range entries {
		gotCounts[entry]++
	}
	wantCounts := make(map[RegistryEntry]int)
	for _, entry := range want {
		wantCounts[entry]++
	}
	if !reflect.DeepEqual(gotCounts, wantCounts) {
		t.Errorf("entries = %+v, want %+v in any order", entries, want)
	}
}

func readTestRegistryFile(t *testing.T, filename string) []byte {
	t.Helper()
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("ReadFile(%q) failed: %v", filename, err)
	}
	return data
}

func assertRegistryPathMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Stat(%q) error = %v, want path to be missing", path, err)
	}
}

func assertRegistryError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("error = %v, want %v", got, want)
	}
}

func assertRegistryFilesystemError(t *testing.T, got, want error) {
	t.Helper()
	var pathError *os.PathError
	if !errors.As(want, &pathError) {
		t.Fatalf("filesystem setup error = %v, want *os.PathError", want)
	}
	assertRegistryError(t, got, pathError.Err)
}
