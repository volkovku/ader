package piper

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/text/language"
)

func automaticVoice(bookLanguage string) (string, error) {
	tag, _ := language.Parse(bookLanguage)
	base, _, _ := tag.Raw()
	switch base.String() {
	case "ru":
		return "ru_RU-dmitri-medium.onnx", nil
	case "en":
		return "en_US-ljspeech-medium.onnx", nil
	case "und":
		return "", fmt.Errorf("could not determine the speech language (available voices: Russian and English)")
	default:
		return "", fmt.Errorf("no automatic voice for %s (available voices: Russian and English)", bookLanguage)
	}
}

var assetClient = &http.Client{Timeout: 30 * time.Minute}

func (e Engine) resources(ctx context.Context, bookLanguage string) (python, model string, err error) {
	python, model = e.Python, e.Model
	if !managed {
		if model == "" {
			return "", "", fmt.Errorf("choose a Piper voice with -piper-model")
		}
		if python == "" {
			python = "python3"
		}
		return python, model, nil
	}
	if python != "" && model != "" {
		return python, model, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", "", err
	}
	cache = filepath.Join(cache, "ader", "piper", "downloads")
	var groups []assetGroup
	if python == "" {
		groups = append(groups, runtimeAssets)
		python = filepath.Join(cache, runtimeAssets.directory, "python", "bin", "python3.12")
	}
	if model == "" {
		name, err := automaticVoice(bookLanguage)
		if err != nil {
			return "", "", err
		}
		voice := voiceAssets(name)
		groups = append(groups, voice)
		model = filepath.Join(cache, voice.directory, name)
	}
	err = installAssets(ctx, cache, groups, e.Download, assetClient)
	return python, model, err
}
