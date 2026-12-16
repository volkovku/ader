package piper

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownloadConsentProgressAndReuse(t *testing.T) {
	const payload = "voice contents"
	asset := downloadAsset{"voice.onnx", "https://example.test/voice", int64(len(payload)), fmt.Sprintf("%x", sha256.Sum256([]byte(payload))), fileAsset}
	group := assetGroup{"voice", []downloadAsset{asset}}
	requests := 0
	client := &http.Client{Transport: downloadTransport(func(*http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})}
	dir := t.TempDir()
	if err := installAssets(context.Background(), dir, []assetGroup{group}, DownloadUI{}, client); !errors.Is(err, ErrDownloadDeclined) || requests != 0 {
		t.Fatalf("without approval got %v and %d requests", err, requests)
	}
	var progress DownloadProgress
	complete := false
	ui := DownloadUI{
		Confirm:  func(_ context.Context, size int64) bool { return size == int64(len(payload)) },
		Progress: func(update DownloadProgress) { progress = update },
		Completed: func() {
			_, err := os.Stat(filepath.Join(dir, "voice", "voice.onnx"))
			complete = err == nil
		},
	}
	if err := installAssets(context.Background(), dir, []assetGroup{group}, ui, client); err != nil {
		t.Fatal(err)
	}
	if !complete || progress.Received != int64(len(payload)) || progress.Total != progress.Received || progress.BytesPerSecond <= 0 {
		t.Fatalf("unexpected progress: %+v", progress)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "voice", "voice.onnx")); err != nil || string(got) != payload {
		t.Fatalf("wrong cached asset: %q, %v", got, err)
	}
	if err := installAssets(context.Background(), dir, []assetGroup{group}, DownloadUI{}, client); err != nil || requests != 1 {
		t.Fatalf("cache reuse got %v and %d requests", err, requests)
	}
}

func TestDownloadRejectsInvalidPayload(t *testing.T) {
	group := assetGroup{"voice", []downloadAsset{{"voice.onnx", "https://example.test/voice", 3, strings.Repeat("0", 64), fileAsset}}}
	client := &http.Client{Transport: downloadTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("bad"))}, nil
	})}
	dir := t.TempDir()
	ui := DownloadUI{Confirm: func(context.Context, int64) bool { return true }}
	if err := installAssets(context.Background(), dir, []assetGroup{group}, ui, client); err == nil {
		t.Fatal("accepted an invalid checksum")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("invalid payload left cache entries: %v, %v", entries, err)
	}
}

func TestDownloadInstallsWheel(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	file, err := writer.Create("piper_tts/__init__.py")
	if err != nil {
		t.Fatal(err)
	}
	const payload = "# Piper package"
	if _, err := io.WriteString(file, payload); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	group := assetGroup{"runtime", []downloadAsset{{"Piper wheel", "https://example.test/package", int64(archive.Len()), fmt.Sprintf("%x", sha256.Sum256(archive.Bytes())), wheelArchive}}}
	client := &http.Client{Transport: downloadTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(archive.Bytes()))}, nil
	})}
	dir := t.TempDir()
	ui := DownloadUI{Confirm: func(context.Context, int64) bool { return true }}
	if err := installAssets(context.Background(), dir, []assetGroup{group}, ui, client); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "runtime", "python", "lib", "python3.12", "site-packages", "piper_tts", "__init__.py"))
	if err != nil || string(got) != payload {
		t.Fatalf("wheel installation got %q, %v", got, err)
	}
}

type downloadTransport func(*http.Request) (*http.Response, error)

func (f downloadTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
