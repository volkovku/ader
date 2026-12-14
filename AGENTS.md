# AGENTS.md

Guidance for AI coding agents working on this repository.

## Packages

Use [`gocui`](https://github.com/jroimartin/gocui) to build TUI.

## Documentation

All docs should be written in English.

## Application

This is a TUI application for read books in fb2, epub and txt formats.

## Specs

App specs can be found in (./specs/)[./specs/README.md] folder.

## Code navigation

Prefer to use `golsp mcp`.
If golsp mcp not found prefer `rg`.

## Code flow

Code in order of:
1. Add or edit specs corresponding to conversation
2. Add, replace or delete unit tests corresponding to specs.
3. Write code till tests will be green.
