# ~~Re~~ader

![The cover of Alice's Adventures in Wonderland rendered in Ader with colored terminal half-blocks](docs/images/ader-cover.png)

![Ader displaying Chapter I of Alice's Adventures in Wonderland in a two-page spread, with chapter markers on the progress bar](docs/images/ader-reading.png)

Ader is a keyboard-driven terminal ebook reader for EPUB 2 and 3, FB2, and ZIP archives containing a single FB2 book. Read one page at a time or in a two-page spread, then pick up at the same passage after reopening a book or resizing the terminal.

## Build and run

From the repository root, use Go 1.21 or newer and a Unicode terminal with 256-color support.

```sh
go build -o ader ./cmd/ader
./ader path/to/book.epub
```

Run `./ader` with no arguments to resume the last opened book. Use `./ader -dir path/to/books` to set the initial folder in the file browser.

Use `./ader -speech-plan path/to/book.epub` to export sentences, prosody and stress annotations as JSON. Add `-stress-lexicon path/to/words.txt` to supply Russian word forms with marked stress. [Speech planning specification](specs/speech-planning.md)

## Read aloud with Piper

On Linux amd64, press `s` to start reading aloud from the visible page or spread. Ader highlights the spoken phrase and turns pages automatically. Press `Space` to pause or resume at the current audio position. Press `Tab` or `Shift+Tab` to select the next or previous phrase. The selection is highlighted immediately and the speech resumes after a brief pause, so you can press either key again to move farther. Press `s` again to stop. The narration footer shows these shortcuts. Piper synthesizes sentences in order and prepares up to three ahead while audio plays. Use `-tts-wav` to synthesize the whole book to a new WAV file. Ader asks permission before downloading Piper and the selected voice. Press `y` to approve or `n` to decline. After approval it shows download progress, installs the resources into the user cache, and continues automatically. Cached resources work offline.

```sh
./dist/ader-linux-amd64 path/to/book.epub
./dist/ader-linux-amd64 -tts-wav book.wav path/to/book.epub
```

Ader selects Dmitri for Russian and LJSpeech for English. It uses the book's language metadata when present and samples the opening text of untagged books. Ader selects the corresponding pronunciation dictionary and adds Russian stress annotations automatically. `-piper-model` and `-stress-lexicon` can override the defaults. [Dmitri model card](https://huggingface.co/rhasspy/piper-voices/blob/2f358b6a560e3a913ebf509b2f3344f20b367f94/ru/ru_RU/dmitri/medium/MODEL_CARD) · [LJSpeech model card](https://huggingface.co/rhasspy/piper-voices/blob/bae641dcb5a608cff81ccaf7ff018baaca1a33e1/en/en_US/ljspeech/medium/MODEL_CARD)

Build with `CGO_ENABLED=1 go build -o dist/ader-linux-amd64 ./cmd/ader` on Linux amd64. Ader downloads verified resources from GitHub, PyPI and Hugging Face after approval and uses the system audio service or ALSA for playback. Other builds support a separately installed `piper-tts`, a model supplied with `-piper-model`, and `ffplay` for playback. With `ffplay`, Ader estimates the resume position from the elapsed playback time. [Piper installation and voices](https://github.com/OHF-Voice/piper1-gpl/blob/main/docs/CLI.md)

## Try it with Alice

The screenshots show the cover and first chapter of Lewis Carroll's *Alice's Adventures in Wonderland*. Download the EPUB3 edition and place `pg11-images-3.epub` in the repository root, or pass the path to your copy. [Project Gutenberg ebook page](https://www.gutenberg.org/ebooks/11)

```sh
./ader ./pg11-images-3.epub
```

1. On the first open, look for the cover at the start of the book.
2. Press `o` to open Chapters. Press `/`, type `rabbit-hole`, and press Enter to find the chapter. Press Enter again to open it.
3. Use `j` and `k` to turn pages, `l` to switch layouts, and `t` to preview themes. Press `?` for the shortcuts available on the current screen.

## Features

- **Reading layout.** The text reflows to fit the terminal. Chapter headings keep their opening text or illustration with them when there is room on a page.
- **Covers and illustrations.** Embedded PNG, JPEG, and GIF images render natively in Kitty, Ghostty, and WezTerm through Kitty Graphics. Other terminals, including sessions inside tmux, display them with colored half-blocks.
- **Chapter navigation and progress.** Browse the table of contents with a live text preview and regular-expression search. A progress bar marks chapter starts and reaches 100% when the final page is visible.
- **Recents and file browsing.** Reopen recent books at their saved positions, or browse by author and title or by filename. The browser uses series numbers when available and labels each book's format.
- **Themes and local history.** Preview themes before applying them, including Gruvbox, Catppuccin, Kanagawa, and Nord. A local JSON Lines journal remembers reading positions, the selected theme, and the file browser display mode. It compacts automatically when an append would take it over 1 MB.

## Keyboard shortcuts

| Key | Action |
| --- | --- |
| `j`, Right, Page Down | Turn forward |
| `k`, Left, Page Up | Turn backward |
| `l` | Switch between a single page and a spread |
| `o` | Open Chapters, Recents, or File System |
| `t` | Open the theme picker |
| `?` | Show help for the current screen |
| `q` or Ctrl+C | Quit |

In the book dialog, use Tab to switch tabs, Up and Down to select, Enter to open, and Esc to close. In File System, press `m` to switch labels, `h` to go home, or `c` to return to the launch directory.

See the [specifications](specs/README.md) for layout, supported book formats, and journal locations. Run `go test ./...` to check the implementation.
