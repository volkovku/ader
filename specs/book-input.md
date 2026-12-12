# Book input

## Requirements

| ID | Behavior |
| --- | --- |
| INPUT-01 | The Go entry point in `cmd/ader` accepts zero or one positional path. With no path it reopens the last book from the reading history at its saved position. If there is no opening event or the last book's file is missing, it opens the empty reader. An explicit path takes precedence over history. An unreadable, unsupported or malformed book produces an error on stderr and exit status 1. Extra arguments produce usage text and exit status 2. |
| INPUT-02 | Accept a standalone FB2 document or a ZIP archive containing exactly one FB2 file. Match extensions case-insensitively, including member names inside subdirectories. Read the selected member directly from the archive. Report an error for zero or multiple candidates. |
| INPUT-03 | Importers produce an ordered logical book independent of the terminal, theme and page size. The model carries title, authors, language, contents, hierarchical table-of-contents entries, cover reference and resources keyed by ID. |
| INPUT-04 | Preserve nested sections, chapter and book titles, paragraphs, quotations, verse and explicit breaks. The shared model also supports lists. Inline content retains text order, emphasis, strong formatting, links and image references. Internal links use book-wide target IDs. Resources carry a media type and bytes. |
| INPUT-05 | Decode FB2 text in its declared encoding, including UTF-8 and Windows-1251. Preserve the order of bodies, including notes. Import author names, title, language, cover reference and embedded binary resources when supplied. A section title is a chapter heading. The primary body's title supplies the printed title page. |

## Acceptance examples

| Given | When | Then |
| --- | --- | --- |
| A valid book and a ZIP containing that same book plus an unrelated image | Open each path at the same terminal size | Both sessions show the same title, reading order and page count. No extracted copy is required. |
| A ZIP with two FB2 members | Start the reader with that path | It reports the ambiguity and exits before entering the TUI. A ZIP containing only an image reports a missing FB2 member. |
| A Windows-1251 book with Cyrillic text, nested strong/emphasis, a note link and a cover | Decode the document | The model contains the decoded text, both style flags, the link target and the decoded cover resource. |
| A book with a printed byline differing from its catalog author | Open its title page | The reader shows the printed byline once. Missing author or title information falls back to available metadata. |

## Verification

Run `go test ./internal/fb2 ./internal/tui`. The decoder fixture checks encoding, metadata, inline runs, notes and cover data. The title-page test checks the printed byline and metadata fallback. [Decoder tests](../internal/fb2/decode_test.go) · [Title-page tests](../internal/tui/pages_test.go)

For the archive acceptance example, run `go run ./cmd/ader path/to/book.fb2.zip` and repeat with the standalone FB2. The previously exercised sample is `Bronte_Grozovoy-pereval.TAbkSA.756381.fb2.zip`, a local copy of *Wuthering Heights*.
