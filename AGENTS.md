# AGENTS.md

Guidance for AI coding agents working on this repository.

## Application & Domain
* **Purpose:** A terminal reader for FB2, EPUB and MOBI. Check the [format dispatcher](internal/bookfile/open.go) for supported extensions and archive rules. Opening a ZIP directly selects its single FB2 book. INPX can select a specific FB2, EPUB or MOBI member in a ZIP or 7z volume.
* **UI Framework:** Use [`gocui`](https://github.com/jroimartin/gocui) to build the TUI.
* **Language:** All documentation, specs, comments, and identifiers must be written in English.

## Architecture

Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing the TUI layout, feature boundaries, or navigation.

## Verification

`TestCopyNoticeAnimation` is flaky. If it is the only failing test, report the failure and ask the user whether to rerun it. Wait for their answer before starting any run that includes it.
