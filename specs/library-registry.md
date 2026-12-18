# Library registry

## 1. Context and assumptions

The registry stores directory library paths and optional names in a per-user JSON file. It provides Go operations to add, remove, rename, and list entries. The caller decides how to present entries and what to display for an empty name.

## 2. Go contracts

The module is `ader`. In package `ader/internal/library`, define the following contracts and entry points in `internal/library/registry.go`. Tests use `internal/library/registry_test.go`. The built-in filesystem is the storage dependency. The explicit constructor lets callers and tests select a separate registry file.

```go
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

func NewRegistry() (*Registry, error)
func NewRegistryAt(filename string) (*Registry, error)
func (registry *Registry) Add(ctx context.Context, path, name string) error
func (registry *Registry) Remove(ctx context.Context, path string) error
func (registry *Registry) Rename(ctx context.Context, path, name string) error
func (registry *Registry) List(ctx context.Context) ([]RegistryEntry, error)
```

In `ader/internal/filelock`, expose `func Exclusive(file *os.File) error` by moving and renaming the existing platform-specific exclusive lock implementations from `internal/history/lock_unix.go` and `internal/history/lock_windows.go` into counterparts under `internal/filelock/`. Preserve their build constraints and lock semantics. Update the reading history caller in `internal/history/history.go` to use the shared function and keep its existing file lifetime and error behavior. A successful lock is held until the caller closes the file.

## 3. Execution logic and invariants

1. `NewRegistry` calls `os.UserConfigDir` and selects `ader/libraries.json` beneath that directory. Propagate configuration-location errors. `NewRegistryAt` rejects an empty filename with an error matching `ErrInvalidRegistryFile`, resolves a nonempty filename with `filepath.Abs`, and stores the result. Both constructors perform no registry file I/O.
2. All operations take a non-nil context. Check its error before any other work and again after reading or acquiring the writer lock. Before starting publication, check the context once more. A context that becomes done after a successful publication does not turn the committed mutation into an error. For `List`, return nil results with any error and check context before returning results. Ordinary filesystem operations and exclusive lock acquisition run synchronously.
3. For a mutation, reject an empty path or an invalid UTF-8 path with an error matching the existing `ErrInvalidDirectory`. Derive the key using `filepath.Abs` and wrap a resolution error. Relative paths resolve against the working directory when the operation is called. Compare keys exactly after path cleaning. Do not stat the library target, expand a tilde, resolve symlinks, or apply case folding. For `Add` and `Rename`, store `name` verbatim, including leading and trailing spaces and empty strings. Reject invalid UTF-8 names with `ErrInvalidLibraryName` so JSON storage cannot silently change them.
4. Read the registry file from disk for every operation. A missing file represents zero entries. The JSON root is an array of objects with string fields `name` and `path`, where an omitted name reads as empty. Persist both fields, including empty names. Unmarshal the whole file so extra JSON values or trailing garbage cause an error. Reject a null root, malformed data, duplicate paths, non-absolute paths, and persisted paths different from their cleaned form. Errors decoding or validating registry data match `ErrInvalidRegistryFile`. Preserve the source error for filesystem failures. A list call creates no files and returns a caller-owned slice of entries. Presentation order is unspecified.
5. To mutate, first create the configuration parent directory if necessary with permissions 0700. Open the separate file at `filename + ".lock"` with create and read-write flags and mode 0600. Acquire an exclusive lock, and retain it across reading, changing and publishing the registry. Close the lock file on every exit. All instances sharing the same file path serialize their updates, including instances in other processes. Release by closing and keep the lock file in place between calls.
6. `Add` appends a record and returns `ErrLibraryAlreadyRegistered` for an existing key. `Remove` removes the record only. `Rename` updates only its name. For either operation, an absent key returns `ErrLibraryNotRegistered`. A successful rename to the existing name may return without writing. Mutations never access files in registered library directories.
7. Encode the full result as a JSON array, including `[]` when the last record is removed. Write to a temporary file with mode 0600 in the registry's directory. Sync and close this file before using `os.Rename` to replace the registry file. On errors or cancellation before publication, preserve the existing registry contents and clean up the temporary file. Wrap filesystem errors with operation context and preserve their identity under `errors.Is`. List reads the current published file and requires no lock.

## 4. Behavior scenarios

| ID | Given | When | Then |
| --- | --- | --- | --- |
| TC-01 | An explicit file inside a missing configuration directory | Call `List`, add two paths whose target directories do not exist with the same name, then reopen the registry and list | The initial list is empty and creates no files. Both records persist and the file is a JSON array. |
| TC-02 | The platform user's configuration root points to a temporary directory | Construct `NewRegistry` and add a library with a blank name | The record is stored in `ader/libraries.json` under that root and the JSON name and listed name are both empty. |
| TC-03 | A relative path containing redundant components and its absolute clean equivalent | Add using the relative path, then add its absolute equivalent with another name | The first addition stores the absolute clean path. The second matches `ErrLibraryAlreadyRegistered` and preserves the first name. |
| TC-04 | Two stored entries, including a real target directory with a book file | Rename one entry to a name with surrounding spaces, then to the empty name. Remove both entries | Names survive reload literally, paths stay the same, the library files remain, and the final registry JSON is `[]`. |
| TC-05 | An empty registry and invalid inputs | Remove and rename an unknown path, add an empty or invalid UTF-8 path, add or rename with an invalid UTF-8 name, and construct with an empty filename | Errors match the specified sentinels. No registry JSON file is created by these calls. |
| TC-06 | Registry files with malformed data, two concatenated arrays, duplicate paths, a relative or unclean path, or a null root | List and attempt a mutation against each file | Errors match `ErrInvalidRegistryFile`, list results are nil and the original bytes remain. A hand-written valid record with no name reads as empty. |
| TC-07 | One path whose configuration parent is a regular file, plus a separate valid registry | List and add using the invalid parent. Cancel a context before calling each public operation on the valid registry | Filesystem errors propagate, cancellation returns `context.Canceled`, and the valid file's contents are unchanged. |
| TC-08 | Two registry instances sharing a file, with concurrent additions of distinct paths and repeated additions of another path | Wait for all writes, read through either instance and modify the returned slice, then list again | Every distinct path persists once. Exactly one overlapping add succeeds and the others match `ErrLibraryAlreadyRegistered`. Mutating returned entries does not affect a later list. |

## 5. Scope

The registry covers the Go API and its JSON storage. Rendering, CLI and TUI integration, index creation, and directory availability checks are outside this feature.
