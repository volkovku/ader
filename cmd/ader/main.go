package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"ader/internal/tui"
)

func main() {
	dir := flag.String("dir", "", "initial directory in the file browser")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: ader [-dir directory] [book.fb2 | book.fb2.zip | book.epub]")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 1 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(flag.Arg(0), *dir, flag.NArg() == 0); err != nil {
		fmt.Fprintln(os.Stderr, "ader:", err)
		os.Exit(1)
	}
}

func run(path, browserDir string, resume bool) error {
	workingDir, err := os.Getwd()
	if err != nil {
		return err
	}
	if browserDir != "" {
		browserDir, err = filepath.Abs(browserDir)
		if err != nil {
			return err
		}
		info, err := os.Stat(browserDir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%q is not a directory", browserDir)
		}
	}
	return tui.Run(path, workingDir, browserDir, resume)
}
