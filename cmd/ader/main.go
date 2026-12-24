package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"ader/internal/piper"
	"ader/internal/tts"
	"ader/internal/tui"
)

func main() {
	dir := flag.String("dir", "", "initial directory in the file browser")
	speechPlan := flag.Bool("speech-plan", false, "write an intermediate speech plan as JSON")
	stressLexicon := flag.String("stress-lexicon", "", "Russian stress lexicon for speech planning and synthesis")
	piperModel := flag.String("piper-model", "", "path to a Piper voice (.onnx)")
	piperPython := flag.String("piper-python", "", "use an existing Python interpreter with piper-tts installed")
	wav := flag.String("tts-wav", "", "write the book's speech to a new WAV file")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: ader [-dir directory] [book.fb2 | book.fb2.zip | book.epub | book.mobi]")
		fmt.Fprintln(flag.CommandLine.Output(), "       ader -speech-plan [-stress-lexicon path] book")
		fmt.Fprintln(flag.CommandLine.Output(), "       ader -tts-wav output.wav [-piper-model voice.onnx] book")
		flag.PrintDefaults()
	}
	flag.Parse()
	engine := piper.Engine{Model: *piperModel, Python: *piperPython}
	if flag.NArg() > 1 || ((*speechPlan || *wav != "") && flag.NArg() != 1) ||
		(*speechPlan && (*wav != "" || *piperModel != "" || *piperPython != "")) ||
		(*piperPython != "" && !engine.Available()) || (!*speechPlan && *wav == "" && !engine.Available() && *stressLexicon != "") {
		flag.Usage()
		os.Exit(2)
	}
	err := execute(flag.Arg(0), *dir, flag.NArg() == 0, *speechPlan, *stressLexicon, *wav, engine)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ader:", err)
		os.Exit(1)
	}
}

func execute(path, browserDir string, resume, speechPlan bool, lexiconPath, wav string, engine piper.Engine) error {
	if speechPlan {
		return exportSpeechPlan(os.Stdout, path, lexiconPath)
	}
	options, err := speechOptions(lexiconPath)
	if err != nil {
		return err
	}
	if wav != "" {
		plan, err := loadSpeechPlan(path, options)
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		reported := false
		engine.Download = piper.DownloadUI{
			Confirm: func(ctx context.Context, size int64) bool {
				fmt.Fprintf(os.Stderr, "Download %.1f MiB of Piper resources? [y/N] ", float64(size)/(1<<20))
				answer := make(chan string, 1)
				go func() {
					line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
					answer <- strings.ToLower(strings.TrimSpace(line))
				}()
				select {
				case <-ctx.Done():
					return false
				case line := <-answer:
					return line == "y" || line == "yes"
				}
			},
			Progress: func(update piper.DownloadProgress) {
				reported = true
				fmt.Fprintf(os.Stderr, "\r%-90s", update.String())
			},
		}
		defer func() {
			if reported {
				fmt.Fprintln(os.Stderr)
			}
		}()
		return engine.Export(ctx, plan, wav)
	}
	return run(path, browserDir, resume, engine, options)
}

func run(path, browserDir string, resume bool, engine piper.Engine, options tts.Options) error {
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
	return tui.Run(path, workingDir, browserDir, resume, engine, options)
}
