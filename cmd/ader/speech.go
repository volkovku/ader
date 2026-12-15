package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"ader/internal/bookfile"
	"ader/internal/tts"
)

func exportSpeechPlan(output io.Writer, path, lexiconPath string) error {
	var options tts.Options
	if lexiconPath != "" {
		file, err := os.Open(lexiconPath)
		if err != nil {
			return err
		}
		options.Lexicon, err = tts.ReadLexicon(file)
		file.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", lexiconPath, err)
		}
	}
	b, err := bookfile.Open(path)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(tts.Build(b, options))
}
