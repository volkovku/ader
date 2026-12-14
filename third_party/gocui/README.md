# gocui v0.5.0

This directory contains the library source from [gocui v0.5.0](https://github.com/jroimartin/gocui/tree/v0.5.0) under its original license. The local patch exposes termbox's italic cell attribute and handles the ANSI sequences that enable and clear it, including with 256-color foregrounds. Termbox sends the italic sequence when the terminal advertises that capability.

Run the parser test from the project root with `go test github.com/jroimartin/gocui`.
