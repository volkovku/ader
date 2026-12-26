# ~~Re~~ader

Ader is a keyboard-driven ebook reader for your terminal. It opens EPUB 2 and 3, FB2, MOBI, and ZIP files containing a single FB2 book. You can also search a folder of books or an INPX collection such as Flibusta and open a book without unpacking the collection.

![Ader showing the first chapter of Alice's Adventures in Wonderland in a two-page spread](docs/images/ader-reading.png)

## Build and run

Use Go 1.21 or newer and a Unicode terminal with 256-color support. From the repository root:

```sh
go build -o ader ./cmd/ader
./ader path/to/book.epub
./ader path/to/book.mobi
```

For `.mobi` files, Ader reads classic Mobipocket text with no compression, PalmDOC, or HUFF/CDIC. For a hybrid book it uses the classic rendition. KF8-only and DRM-protected books are unsupported. A MOBI member in an INPX ZIP or 7z volume can be up to 128 MiB after archive decompression.

Run `./ader` without a book path to resume the last book you opened. In the reader, press `o` or `Esc` to open the navigation menu. The shortcuts in the right column work both in the menu and in the reader. Use Up and Down to highlight **Chapters**, **Bookmarks**, **Recent books**, **File System**, **Library**, **Themes**, or **Exit**, then press `Enter`. **Recent books** shows your reading history and progress. Use `./ader -dir path/to/books` to start **File System** in a specific folder.

## Create a directory

In **File System** or export **Folders**, press uppercase `A`, type a name and press `Enter` to create a child of the open folder. The picker stays in the parent and highlights the new directory. Press `Enter` again to open it. If the name already exists, edit it and retry. Press `Esc` to cancel. In File System, lowercase `a` registers the open folder as a library.

## Favorite directories

**File System** and the **Folders** step of export share a list of saved directories. The picker starts on `../` for the parent. Press Up to highlight `./` for the open folder. At the filesystem root only `./` appears before the ordinary entries.

Press `b` to save the highlighted folder without entering it. Ader shows the full path if the notice fits. Repeating the action on the same path is silent. Press `B` to open **Favorites**. The list sorts by full path and selects the open folder when present. Press `Enter` to browse the selected directory or `Esc` to return to the picker. In export, use `F2` or `Ctrl+Enter` to choose the destination.

Use `/` to search full paths with a case-insensitive regular expression. Press `Enter` to find the next match, `n` or `N` to repeat, and `?` for help. Press `d` or Delete to ask about removing an entry. Confirm with lowercase `y` or cancel with lowercase `n` or `Esc`. Ader saves favorites in your reading journal across restarts. Removing a favorite leaves the directory, its contents and library registration intact.

## Add and search a library

1. Open **File System** from **Navigation**. Browse into the folder you want to add and press `a` to register that folder. Give the library a name or leave it blank, then press `Enter`.
2. Press `Esc` to return to the reader. Open **Library** from **Navigation**, select a registered library, and press `Enter`. Ader indexes the library when you open it. The catalog displays how many books it found.
3. Type to search. Use `Tab` or `Shift+Tab` to switch between **All**, **Authors**, **Series**, and **Title**. You can type words in any order, leave the last word unfinished, or make a small typo and still find a match.
4. Press `Enter` on an author or series to browse just its books. You can search within that list, and `Esc` takes you back to the results you came from. In a book list, press `Down` to move from the search box to the results. Press `Enter` on a book to open **Book actions**. Choose **Open book**, **Export**, or a **Go to** action for an author or series. Press `/` to return to the search box, or `s` while the book list has focus to sort by author, series, or title.

Press `Esc` from the catalog to return to the library list.

Ader scans ordinary folders and their subfolders for supported books. If the library folder itself contains `.inpx` catalogs, Ader uses those instead. Keep the catalogs and their book files or archive volumes together. Ader reads FB2, EPUB, and MOBI books directly from ZIP and 7z volumes, including repacked Flibusta collections, without a separate archive tool. It shows progress while reading and indexing catalogs and warns you if it had to skip any catalogs or rows.

Book results show the title, author, and series and number when available. Matches are highlighted, and long selected rows scroll sideways. When an INPX catalog provides a rating, Ader shows it with a colored face. Book lists show the total number of matches and tell you when only the first 500 are shown. An unfiltered author or series list shows all its books.

## Export a library book

1. Select a book in the catalog or a group. Press `Enter`, choose **Export**, then select **FB2**, **FB2.ZIP**, **EPUB** or **MOBI**. Ader converts the logical book, including text, headings, links and supported images. The exported layout depends on the destination format.
2. In **Folders**, press `Enter` to open a highlighted folder. Press `Ctrl+Enter` or `F2` to select the current folder. Ader starts in the launch directory and remembers the last successful destination until you quit. Use `c` for the launch directory, `h` for home and `Backspace` for the parent.
3. The export form needs at least 24 columns and 16 rows. If the terminal is smaller, enlarge it to resume editing. **Folder** shows the directory you chose. Edit the filename stem in **File**, then check the metadata. Ader suggests a filename from the series, number, authors and title, such as `Roads #02. Ivanov. Path.fb2`. It skips missing parts and adds the format suffix automatically. Editing metadata leaves the filename alone. Use `Tab`, `Enter` or Down for the next field, and `Shift+Tab` or Up for the previous one. Separate multiple authors with semicolons. FB2 requires an author and accepts integer series numbers. EPUB accepts dotted positions such as `2.10`. MOBI exports the title and authors.
4. Press `Ctrl+Enter` or `F2` to save. For an existing file, press lowercase `y` to replace it or `n` to edit the name. Ader protects the source file or volume. Press `Esc` at any step to cancel. Saving or canceling returns to the selected book and preserves your reading history.

## Read and navigate

- **Pages:** Read one page at a time or in a two-page spread. Text reflows when you resize the terminal, and Ader keeps your place. It saves your place for each book, including books opened from library archives.
- **Footnotes and internal links** appear in blue with an underline. Press `Tab` to start at the first visible reference or `Shift+Tab` to start at the last. Both keys wrap through the spread in reading order, with the left page before the right. Ader highlights the selected label and shows up to three lines of the destination beside it. The counter shows its place on the spread. Press `Enter` to follow the link. Press `Esc`, `q` or any arrow to close the tooltip without moving. Other reading shortcuts close it and run their usual commands. Ader remembers the last selection while it stays visible on the same spread. The terminal needs at least 20 columns and 7 rows. During narration, press `s` to stop before browsing links.
- **Back and Forward** let you revisit passages after a link or chapter jump. Press `,` to return to the passage you left. Press `.` to go forward again. If you read further before going back, Forward takes you to the passage where you stopped. Following a new link or choosing another chapter clears the forward path. Ader keeps these jumps for the current book until you open a book or quit.
- **Search the current book:** Press `/` and type a Go regular expression. Ader shows the first match at or after your reading position as you type, wrapping to the start if needed. The current match appears in reverse video and other visible matches have a softer background. Press `Enter` to see the chapter and excerpt. When space permits, `[3/5]` shows the third of five matches in book order. Use `n` and `N` to move between matches or `/` for a fresh query. Press `Enter` again to save the jump or `Esc` to return to your original position. Search ignores case by default and treats Russian `е` and `ё` alike. Use `\n` or `\s+` for source line breaks. Opening search stops narration. The terminal needs at least 8 columns and 7 rows.
- **Resume a search:** In the reader, press `n` or `N` to reopen the last confirmed query for this book. These keys select the first or last match on the visible page or spread. If there are no matches there, they find the next or previous match in the book, wrapping at either end. Ader remembers the query when the first Enter opens the preview. Opening another book or quitting clears it.
- **Images:** Covers and illustrations in PNG, JPEG, and GIF display through Kitty Graphics in supported terminals such as Kitty, Ghostty, and WezTerm. In other terminals, including inside tmux, Ader draws them with colored half-blocks.
- **Chapters:** Press `c` to open the table of contents with a text preview. Press `/` in the chapter window to search with a regular expression. The reading progress bar marks where chapters start.
- **Bookmarks:** Press `v`, extend the selection, and press `b` to save a passage. Ader highlights it in italics using the theme’s focus color and remembers it across restarts. A new bookmark replaces every bookmark it overlaps. The caret stays at the end of the passage and Shift lock turns off. Select another passage or leave selection with `Esc` or `q`, then press `B` to browse bookmarks in reading order. Use `/` to search the full text with a case-insensitive regular expression, then `n` or `N` to repeat the search. Press `Enter` to jump to the start or `Esc` to close the list. Outside search, press `d` or Delete to ask about removing the selected bookmark. Check the passage in the question, then press lowercase `y` to delete it or lowercase `n` or `Esc` to cancel.
- **Copy text:** Press `v` to start selecting with Shift off. Press `v` again to toggle Shift on or off. With Shift on, arrows, Ctrl+arrows, Home, End, `[` and `]` extend or shorten the selection from its anchor. Holding Shift also extends the selection. Turning Shift off keeps the range selected. Press `c` to copy it to your system clipboard and return to reading. Copy uses the book's text, not the screen's line wrapping or decoration. If copying fails, press `c` to retry. Press `q` or `Esc` to cancel. Linux requires `wl-copy` (from `wl-clipboard`) on Wayland or `xclip` on X11. macOS and Windows use the system clipboard without extra tools. Clipboard access requires a local desktop session.
- To **translate selected text**, select up to 5,000 Unicode code points and press `t` or `е` on the standard Russian keyboard layout. This sends the selection to Google Translate over HTTPS. Google detects the source language, and Ader chooses the first supported language from your configured keyboard layouts that differs from it. Translation requires a Linux KDE Plasma session with `busctl`, `curl`, and the XKB layout registry. Use the arrow keys or Page Up and Page Down to scroll, `Enter` to retry after an error, and `Esc` to close the translation or cancel a pending request.
- To **translate in your default browser**, press `Shift+T` (or `Е` on the standard Russian layout) while selecting text. Ader uses the same language rules and selection limit, opens Google Translate via `xdg-open`, and keeps your selection and reading position. Press `Shift+T` again after an error. Press `q` or `Esc` to leave selection mode and cancel a pending request.
- **Themes and browsing:** Preview themes before applying them. In File System, `m` switches between author/title and filename labels, `h` goes to your home folder, `Backspace` goes up a folder, and `c` returns to the folder where you launched Ader. Your theme and file label preference are saved locally.

| Key | Action in the reader |
| --- | --- |
| `j`, Right, Page Down | Turn forward |
| `k`, Left, Page Up | Turn backward |
| `l` | Switch between one page and a two-page spread |
| `Tab`, `Shift+Tab` | Preview the next or previous visible reference |
| `Enter` while browsing links | Follow the selected link |
| `Esc`, `q` or any arrow while browsing links | Close the tooltip and stay on this spread |
| `,`, `.` | Go back or forward after a link or chapter jump |
| `/` | Search the current book |
| `n`, `N` | Resume the last confirmed search forward or backward |
| `o`, `Esc` | Open the navigation menu |
| `c` | Open Chapters |
| `B` | Open Bookmarks |
| `b` while selecting | Save a bookmark and continue selecting |
| `r` | Open Recent books |
| `f` | Open File System |
| `L` | Open Library |
| `t` | Preview and choose a theme |
| `?` | Show available shortcuts |
| `q` or `Esc` while selecting | Leave selection and return to reading |
| `q` or Ctrl+C | Quit |

## Read aloud with Piper

On Linux amd64, build with `CGO_ENABLED=1 go build -o ader ./cmd/ader` to let Ader set up Piper for you. It asks before downloading the tools and voice, shows download progress, and reuses the downloaded files offline. It picks Dmitri for Russian and LJSpeech for English. If the book doesn't say what language it's written in, Ader tries to identify it from the opening text.

Press `s` on a reading page to start or stop. Ader highlights the phrase it's reading and turns pages for you. `Space` pauses or resumes. While narration is active, `Tab` and `Shift+Tab` skip to the next or previous phrase, including during pause and phrase selection. Opening the navigation menu or using a direct navigation shortcut stops narration. Press `s` to start it again after returning to the reader.

On other builds, install `piper-tts` in Python and `ffplay` for playback. Pass `-piper-model path/to/voice.onnx` to choose a voice and `-piper-python path/to/python` if you need a specific Python interpreter. You can also supply Russian word forms with marked stress using `-stress-lexicon path/to/words.txt`.

To save the whole book as a new WAV file or export its speech plan as JSON:

```sh
./ader -tts-wav book.wav path/to/book.epub
./ader -speech-plan path/to/book.epub
```

See the [Piper setup guide](https://github.com/OHF-Voice/piper1-gpl/blob/main/docs/CLI.md) and the [speech planning specification](specs/speech-planning.md) for details.

## Try it with Alice

Download the EPUB3 edition of [Alice's Adventures in Wonderland from Project Gutenberg](https://www.gutenberg.org/ebooks/11) and open it with `./ader pg11-images-3.epub`. Look for the cover at the start. Then open **Navigation** with `o`, choose **Chapters**, press `/`, type `rabbit-hole`, and press `Enter` to find the chapter. Press `Enter` again to start reading it.

![The cover of Alice's Adventures in Wonderland drawn with colored terminal half-blocks](docs/images/ader-cover.png)

See the [specifications](specs/README.md) for more about book formats, library search, and where Ader saves its settings. To run the Go tests, use `go test ./...`.
