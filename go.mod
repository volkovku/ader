module ader

go 1.21

require (
	github.com/bodgit/sevenzip v1.6.1
	github.com/gen2brain/malgo v0.11.24
	github.com/jroimartin/gocui v0.5.0
	github.com/mattn/go-runewidth v0.0.9
	github.com/rivo/uniseg v0.4.7
	github.com/stangelandcl/ppmd v0.1.1
	golang.org/x/net v0.33.0
	golang.org/x/sys v0.28.0
	golang.org/x/text v0.21.0
)

require (
	github.com/andybalholm/brotli v1.1.1 // indirect
	github.com/bodgit/plumbing v1.3.0 // indirect
	github.com/bodgit/windows v1.0.1 // indirect
	github.com/hashicorp/golang-lru/v2 v2.0.7 // indirect
	github.com/klauspost/compress v1.17.11 // indirect
	github.com/nsf/termbox-go v1.1.1 // indirect
	github.com/pierrec/lz4/v4 v4.1.22 // indirect
	github.com/spf13/afero v1.11.0 // indirect
	github.com/ulikunitz/xz v0.5.12 // indirect
	go4.org v0.0.0-20200411211856-f5505b9728dd // indirect
)

replace github.com/bodgit/sevenzip => ./third_party/sevenzip

replace github.com/jroimartin/gocui => ./third_party/gocui

replace github.com/nsf/termbox-go => ./third_party/termbox-go
