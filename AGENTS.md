# AGENTS.md

Guidance for AI coding agents working on this repository.

## Application & Domain
* **Purpose:** A TUI (Terminal User Interface) application for reading books in `fb2`, `epub`, and `txt` formats.
* **UI Framework:** Use [`gocui`](https://github.com/jroimartin/gocui) to build the TUI.
* **Language:** All documentation, specs, comments, and identifiers must be written in English.

## Architecture

Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing the TUI layout, feature boundaries, or navigation.

## Verification

`TestCopyNoticeAnimation` is flaky. If it is the only failing test, report the failure and ask the user whether to rerun it. Wait for their answer before starting any run that includes it.
