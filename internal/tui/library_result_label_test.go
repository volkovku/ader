package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/library"

	"github.com/mattn/go-runewidth"
)

func writeLibraryResultFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func libraryResultFB2(title, authors, sequence string) string {
	return fmt.Sprintf(`<FictionBook><description><title-info>%s<book-title>%s</book-title>%s
		</title-info></description><body><section><p>Book content</p></section></body></FictionBook>`,
		authors, title, sequence)
}

func snapshotLibraryResultEntry(entry library.Entry) library.Entry {
	snapshot := entry
	snapshot.Metadata.Authors = slices.Clone(entry.Metadata.Authors)
	if entry.Metadata.SeriesNumber != nil {
		number := *entry.Metadata.SeriesNumber
		snapshot.Metadata.SeriesNumber = &number
	}
	return snapshot
}

func indexedCycleBooks(t *testing.T) []library.Entry {
	t.Helper()
	const (
		ursula = `<author><first-name>Ursula K.</first-name><last-name>Le Guin</last-name></author>`
		lem    = `<author><first-name>Stanislaw</first-name><last-name>Lem</last-name></author>`
	)
	root := t.TempDir()
	writeLibraryResultFile(t, filepath.Join(root, "cycle-02.fb2"),
		libraryResultFB2("A Shared World", ursula+lem, `<sequence name="Cycle" number="2"/>`))
	writeLibraryResultFile(t, filepath.Join(root, "cycle-10.fb2"),
		libraryResultFB2("A Second World", lem, `<sequence name="Cycle" number="10"/>`))
	dir, err := library.NewDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	books, err := dir.BooksBySeries(context.Background(), "Cycle")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 2 || books[0].Metadata.Title != "A Shared World" || books[1].Metadata.Title != "A Second World" {
		t.Fatalf("indexed Cycle books = %+v, want numbered A Shared World then A Second World", books)
	}
	return books
}

func renderLibraryResultRows(t *testing.T, screen *LibrarySearchPresenter, width, height int) []string {
	t.Helper()
	g := newLibraryScreenGUI(t)
	if err := DrawLibraryResultsPane(g, libraryLoadingTheme(), screen, 2, 4, width, height); err != nil {
		t.Fatalf("draw results pane %dx%d: %v", width, height, err)
	}
	view, err := g.View(LibraryResultsView)
	if err != nil {
		t.Fatalf("results view: %v", err)
	}
	return view.BufferLines()
}

func nonblankLibraryResultRows(t *testing.T, rows []string) []string {
	t.Helper()
	end := len(rows)
	for end > 0 && strings.TrimSpace(rows[end-1]) == "" {
		end--
	}
	result := rows[:end]
	for index, row := range result {
		if strings.TrimSpace(row) == "" {
			t.Errorf("result row %d = %q, want a nonblank row between results", index, row)
		}
	}
	return result
}

func TestTC01_LibraryResultLabelPadsIndexedSeriesNumber(t *testing.T) {
	books := indexedCycleBooks(t)
	snapshot := snapshotLibraryResultEntry(books[0])
	const want = "Ursula K. Le Guin, Stanislaw Lem. Cycle #02. A Shared World"
	if got := LibraryResultLabel(books[0]); got != want {
		t.Fatalf("libraryResultLabel(first) = %q, want %q", got, want)
	}
	if !reflect.DeepEqual(books[0], snapshot) {
		t.Errorf("libraryResultLabel changed source entry: got %+v, want %+v", books[0], snapshot)
	}
	if got, want := LibraryResultLabel(books[1]), "Stanislaw Lem. Cycle #10. A Second World"; got != want {
		t.Errorf("libraryResultLabel(second) = %q, want %q", got, want)
	}

	screen := &LibrarySearchPresenter{
		Mode:    LibrarySearchAll,
		Results: LibrarySearchResult{Books: []library.Entry{books[0]}},
	}
	rows := nonblankLibraryResultRows(t, renderLibraryResultRows(t, screen, 80, 6))
	if len(rows) != 1 {
		t.Fatalf("rendered rows = %q, want one row", rows)
	}
	if got := strings.TrimRight(rows[0], " "); got != " --- - | "+want {
		t.Errorf("rendered first book row = %q, want %q", got, " --- - | "+want)
	}
}

func TestTC02_LibraryResultLabelHandlesOmittedFieldsAndFallbacks(t *testing.T) {
	cases := []struct {
		name  string
		entry library.Entry
		want  string
	}{
		{
			name: "missing authors",
			entry: library.Entry{
				ID: library.EntryID{Key: "books/missing-authors.fb2"},
				Metadata: book.Metadata{
					Title: "Only Title", Series: "Cycle", SeriesNumber: book.ParseSeriesNumber("2", false),
				},
			},
			want: "Cycle #2. Only Title",
		},
		{
			name: "missing series",
			entry: library.Entry{
				ID:       library.EntryID{Key: "books/missing-series.fb2"},
				Metadata: book.Metadata{Authors: []string{"Ursula K. Le Guin"}, Title: "A Solo Book"},
			},
			want: "Ursula K. Le Guin. A Solo Book",
		},
		{
			name: "missing number",
			entry: library.Entry{
				ID:       library.EntryID{Key: "books/missing-number.fb2"},
				Metadata: book.Metadata{Authors: []string{"Ursula K. Le Guin"}, Series: "Cycle", Title: "Unnumbered"},
			},
			want: "Ursula K. Le Guin. Cycle. Unnumbered",
		},
		{
			name: "number without series",
			entry: library.Entry{
				ID: library.EntryID{Key: "books/standalone-number.fb2"},
				Metadata: book.Metadata{
					Authors: []string{"Ursula K. Le Guin"}, SeriesNumber: book.ParseSeriesNumber("7", false), Title: "A Numbered Book",
				},
			},
			want: "Ursula K. Le Guin. #7. A Numbered Book",
		},
		{
			name: "whitespace title with series",
			entry: library.Entry{
				ID: library.EntryID{Key: "folder/unnamed.fb2"},
				Metadata: book.Metadata{
					Authors: []string{"Loose Author"}, Series: "Cycle", Title: " \t\n ",
				},
			},
			want: "Loose Author. Cycle. unnamed.fb2",
		},
		{
			name: "whitespace title with standalone number",
			entry: library.Entry{
				ID: library.EntryID{Key: "nested/blank.fb2"},
				Metadata: book.Metadata{
					Authors: []string{"Loose Author"}, SeriesNumber: book.ParseSeriesNumber("7", false), Title: "\u2003\t",
				},
			},
			want: "Loose Author. #7. blank.fb2",
		},
		{
			name: "all fields omitted",
			entry: library.Entry{
				ID: library.EntryID{Key: "folder/loose.fb2"},
			},
			want: "loose.fb2",
		},
		{
			name: "only title",
			entry: library.Entry{
				ID:       library.EntryID{Key: "only-title.fb2"},
				Metadata: book.Metadata{Title: "Bare Title"},
			},
			want: "Bare Title",
		},
		{
			name: "non-whitespace control sanitized",
			entry: library.Entry{
				ID:       library.EntryID{Key: "control.fb2"},
				Metadata: book.Metadata{Title: "A\x7fB"},
			},
			want: "A B",
		},
		{
			name: "unicode and punctuation preserved",
			entry: library.Entry{
				ID: library.EntryID{Key: "characters.fb2"},
				Metadata: book.Metadata{
					Authors:      []string{"Лев Толстой", "Stanisław Lem"},
					Series:       "Хроника",
					SeriesNumber: book.ParseSeriesNumber("2", false),
					Title:        "Война и мир!",
				},
			},
			want: "Лев Толстой, Stanisław Lem. Хроника #2. Война и мир!",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := snapshotLibraryResultEntry(tc.entry)
			got := LibraryResultLabel(tc.entry)
			if got != tc.want {
				t.Errorf("libraryResultLabel() = %q, want %q", got, tc.want)
			}
			if !reflect.DeepEqual(tc.entry, snapshot) {
				t.Errorf("libraryResultLabel changed source entry: got %+v, want %+v", tc.entry, snapshot)
			}
			for _, stray := range []string{"  ", "\x00", "..", ". .", "#.", "# "} {
				if strings.Contains(got, stray) {
					t.Errorf("libraryResultLabel() = %q contains stray %q", got, stray)
				}
			}
			if strings.HasPrefix(got, ".") || strings.HasSuffix(got, ".") || strings.HasSuffix(got, "#") {
				t.Errorf("libraryResultLabel() = %q has a dangling separator", got)
			}
		})
	}

	t.Run("indexed loose filename fallback", func(t *testing.T) {
		root := t.TempDir()
		writeLibraryResultFile(t, filepath.Join(root, "nested", "unnamed.fb2"),
			libraryResultFB2(" \t ", `<author><first-name>Loose</first-name><last-name>Author</last-name></author>`, ""))
		dir, err := library.NewDirectory(root)
		if err != nil {
			t.Fatal(err)
		}
		books, err := dir.BooksByAuthor(context.Background(), "Loose Author")
		if err != nil || len(books) != 1 {
			t.Fatalf("BooksByAuthor = %+v, %v, want one indexed book", books, err)
		}
		entry := books[0]
		if entry.Metadata.Title != "" || entry.ID.Key != "nested/unnamed.fb2" {
			t.Fatalf("indexed entry = %+v, want empty title at nested/unnamed.fb2", entry)
		}
		snapshot := snapshotLibraryResultEntry(entry)
		const want = "Loose Author. unnamed.fb2"
		if got := LibraryResultLabel(entry); got != want {
			t.Errorf("libraryResultLabel(loose) = %q, want %q", got, want)
		}
		if !reflect.DeepEqual(entry, snapshot) {
			t.Errorf("libraryResultLabel changed loose entry: got %+v, want %+v", entry, snapshot)
		}
	})

	t.Run("indexed INPX member fallback", func(t *testing.T) {
		root := t.TempDir()
		writeTUIZipFile(t, filepath.Join(root, "catalog.inpx"),
			tuiZipEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;SERIES;SERNO;FILE;EXT;FOLDER;DEL")},
			tuiZipEntry{name: "catalog.inp", data: []byte(tuiINPXRow(
				"INPX Author", "   ", "", "", `sub\dir\secret-member`, "fb2", `vols\vol.zip`, "0",
			))},
		)
		dir, err := library.NewDirectory(root)
		if err != nil {
			t.Fatal(err)
		}
		books, err := dir.BooksByAuthor(context.Background(), "INPX Author")
		if err != nil || len(books) != 1 {
			t.Fatalf("BooksByAuthor = %+v, %v, want one INPX book", books, err)
		}
		entry := books[0]
		const wantKey = "vols/vol.zip\x00sub/dir/secret-member.fb2"
		if entry.ID.Key != wantKey || entry.Metadata.Title != "" || entry.Filename() != "secret-member.fb2" {
			t.Fatalf("indexed INPX entry = %+v (filename %q), want empty title and key %q", entry, entry.Filename(), wantKey)
		}
		snapshot := snapshotLibraryResultEntry(entry)
		const want = "INPX Author. secret-member.fb2"
		got := LibraryResultLabel(entry)
		if got != want {
			t.Errorf("libraryResultLabel(INPX) = %q, want %q", got, want)
		}
		for _, leaked := range []string{"vols", "vol.zip", "sub", "dir", "\x00"} {
			if strings.Contains(got, leaked) {
				t.Errorf("libraryResultLabel(INPX) = %q exposes opaque location %q", got, leaked)
			}
		}
		if !reflect.DeepEqual(entry, snapshot) {
			t.Errorf("libraryResultLabel changed INPX entry: got %+v, want %+v", entry, snapshot)
		}
	})
}

func TestTC03_LibraryResultLabelRendersAcrossBookListsNamesAndWidths(t *testing.T) {
	books := indexedCycleBooks(t)
	wantBooks := []string{
		"Ursula K. Le Guin, Stanislaw Lem. Cycle #02. A Shared World",
		"Stanislaw Lem. Cycle #10. A Second World",
	}
	bookLists := []struct {
		name   string
		screen *LibrarySearchPresenter
	}{
		{
			name:   "general",
			screen: &LibrarySearchPresenter{Mode: LibrarySearchAll, Results: LibrarySearchResult{Books: books}},
		},
		{
			name:   "title",
			screen: &LibrarySearchPresenter{Mode: LibrarySearchTitles, Results: LibrarySearchResult{Books: books}},
		},
		{
			name: "author group",
			screen: &LibrarySearchPresenter{
				Mode:    LibrarySearchAuthors,
				Group:   &LibraryGroupView{Name: "Stanislaw Lem"},
				Results: LibrarySearchResult{Books: books},
			},
		},
		{
			name: "series group",
			screen: &LibrarySearchPresenter{
				Mode:    LibrarySearchSeries,
				Group:   &LibraryGroupView{Name: "Cycle"},
				Results: LibrarySearchResult{Books: books},
			},
		},
	}
	nameLists := []struct {
		name   string
		screen *LibrarySearchPresenter
		want   []string
	}{
		{
			name: "author names",
			screen: &LibrarySearchPresenter{
				Mode: LibrarySearchAuthors,
				Results: LibrarySearchResult{
					Names: []string{"Ursula K. Le Guin", "Stanislaw Lem"},
					Books: books,
				},
			},
			want: []string{"Ursula K. Le Guin", "Stanislaw Lem"},
		},
		{
			name: "series names",
			screen: &LibrarySearchPresenter{
				Mode: LibrarySearchSeries,
				Results: LibrarySearchResult{
					Names: []string{"Cycle", "Хроника"},
					Books: books,
				},
			},
			want: []string{"Cycle", "Хроника"},
		},
	}
	widths := []struct {
		name    string
		width   int
		clipped bool
	}{
		{name: "normal", width: 80},
		{name: "narrow", width: 30, clipped: true},
	}

	for _, widthCase := range widths {
		for _, list := range bookLists {
			t.Run(widthCase.name+"/"+list.name, func(t *testing.T) {
				want := slices.Clone(wantBooks)
				contentWidth := widthCase.width - 4
				prefix := ""
				bodyWidth := contentWidth
				if contentWidth >= scrollTestPrefixWidth+scrollTestMinBodyWidth {
					prefix = "--- - | "
					bodyWidth = contentWidth - scrollTestPrefixWidth
				}
				if widthCase.clipped {
					for index, label := range want {
						if runewidth.StringWidth(label) > bodyWidth {
							want[index] = runewidth.Truncate(label, bodyWidth, "…")
						}
					}
				}
				rows := nonblankLibraryResultRows(t, renderLibraryResultRows(t, list.screen, widthCase.width, 8))
				if len(rows) != len(want) {
					t.Fatalf("rendered rows = %q, want %d rows", rows, len(want))
				}
				for index, row := range rows {
					if got := strings.TrimRight(row, " "); got != " "+prefix+want[index] {
						t.Errorf("row %d = %q, want %q", index, got, " "+prefix+want[index])
					}
					if widthCase.clipped {
						if !strings.HasSuffix(strings.TrimRight(row, " "), "…") {
							t.Errorf("narrow row %d = %q, want ellipsis clipping", index, row)
						}
						if cellWidth := runewidth.StringWidth(row); cellWidth > widthCase.width-2 {
							t.Errorf("narrow row %d width = %d, want within %d interior columns: %q",
								index, cellWidth, widthCase.width-2, row)
						}
					}
				}
			})
		}
		for _, list := range nameLists {
			t.Run(widthCase.name+"/"+list.name, func(t *testing.T) {
				rows := nonblankLibraryResultRows(t, renderLibraryResultRows(t, list.screen, widthCase.width, 8))
				if len(rows) != len(list.want) {
					t.Fatalf("rendered name rows = %q, want %d rows", rows, len(list.want))
				}
				for index, row := range rows {
					if got := strings.TrimRight(row, " "); got != " "+list.want[index] {
						t.Errorf("name row %d = %q, want plain name %q", index, got, " "+list.want[index])
					}
					if widthCase.clipped {
						if cellWidth := runewidth.StringWidth(row); cellWidth > widthCase.width-2 {
							t.Errorf("narrow name row %d width = %d, want within %d interior columns: %q",
								index, cellWidth, widthCase.width-2, row)
						}
					}
				}
			})
		}
	}
}
