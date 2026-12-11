package main

import (
	"fmt"
	"os"

	"ader/internal/book"
	"ader/internal/fb2"
	"ader/internal/tui"
)

func main() {
	if len(os.Args) > 2 {
		fmt.Fprintln(os.Stderr, "usage: ader [book.fb2 | book.fb2.zip]")
		os.Exit(2)
	}
	var b *book.Book
	if len(os.Args) == 2 {
		var err error
		b, err = fb2.Open(os.Args[1])
		if err != nil {
			fmt.Fprintf(os.Stderr, "ader: %s: %v\n", os.Args[1], err)
			os.Exit(1)
		}
	}
	if err := tui.Run(b); err != nil {
		fmt.Fprintln(os.Stderr, "ader:", err)
		os.Exit(1)
	}
}
