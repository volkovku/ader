module ader

go 1.21

require (
	github.com/gen2brain/malgo v0.11.24
	github.com/jroimartin/gocui v0.5.0
	github.com/mattn/go-runewidth v0.0.9
	github.com/rivo/uniseg v0.4.7
	golang.org/x/net v0.33.0
	golang.org/x/text v0.21.0
)

require github.com/nsf/termbox-go v1.1.1 // indirect

replace github.com/jroimartin/gocui => ./third_party/gocui


replace github.com/nsf/termbox-go => ./third_party/termbox-go
