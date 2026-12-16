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
	options, err := speechOptions(lexiconPath)
	if err != nil {
		return err
	}
	plan, err := loadSpeechPlan(path, options)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(plan)
}

func speechOptions(lexiconPath string) (tts.Options, error) {
	if lexiconPath == "" {
		return tts.Options{}, nil
	}
	file, err := os.Open(lexiconPath)
	if err != nil {
		return tts.Options{}, err
	}
	defer file.Close()
	lexicon, err := tts.ReadLexicon(file)
	if err != nil {
		return tts.Options{}, fmt.Errorf("%s: %w", lexiconPath, err)
	}
	return tts.Options{Lexicon: lexicon}, nil
}

func loadSpeechPlan(path string, options tts.Options) (tts.Plan, error) {
	b, err := bookfile.Open(path)
	if err != nil {
		return tts.Plan{}, err
	}
	return tts.Build(b, options), nil
}
