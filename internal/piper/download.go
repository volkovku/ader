package piper

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type DownloadUI struct {
	Confirm   func(context.Context, int64) bool
	Progress  func(DownloadProgress)
	Completed func()
}

var ErrDownloadDeclined = errors.New("Piper download declined")

type DownloadProgress struct {
	Received, Total int64
	Installing      bool
	BytesPerSecond  float64
}

func (p DownloadProgress) String() string {
	phase := "Downloading Piper"
	if p.Installing {
		phase = "Installing Piper"
	}
	status := fmt.Sprintf("%s %d%% (%.1f/%.1f MiB)", phase, p.Received*100/p.Total, float64(p.Received)/(1<<20), float64(p.Total)/(1<<20))
	if estimate := p.TransferEstimate(); estimate != "" {
		status += " · " + estimate
	}
	return status
}

func (p DownloadProgress) TransferEstimate() string {
	if p.Installing || p.BytesPerSecond <= 0 || p.Received >= p.Total {
		return ""
	}
	var rate string
	switch {
	case p.BytesPerSecond >= 1<<20:
		rate = fmt.Sprintf("%.1f MiB/s", p.BytesPerSecond/(1<<20))
	case p.BytesPerSecond >= 1<<10:
		rate = fmt.Sprintf("%.1f KiB/s", p.BytesPerSecond/(1<<10))
	default:
		rate = fmt.Sprintf("%.0f B/s", p.BytesPerSecond)
	}
	seconds := int64(math.Ceil(float64(p.Total-p.Received) / p.BytesPerSecond))
	var eta string
	switch {
	case seconds >= 3600:
		eta = fmt.Sprintf("%dh%02dm", seconds/3600, seconds/60%60)
	case seconds >= 60:
		eta = fmt.Sprintf("%dm%02ds", seconds/60, seconds%60)
	default:
		eta = fmt.Sprintf("%ds", seconds)
	}
	return rate + " · ETA " + eta
}

type assetKind uint8

const (
	fileAsset assetKind = iota
	pythonArchive
	wheelArchive
)

type downloadAsset struct {
	name, url string
	size      int64
	digest    string
	kind      assetKind
}

type assetGroup struct {
	directory string
	files     []downloadAsset
}

func installAssets(ctx context.Context, root string, groups []assetGroup, ui DownloadUI, client *http.Client) error {
	var missing []assetGroup
	progress := DownloadProgress{}
	for _, group := range groups {
		path := filepath.Join(root, group.directory)
		info, err := os.Stat(path)
		if err == nil {
			if !info.IsDir() {
				return fmt.Errorf("Piper cache path is not a directory: %s", path)
			}
			continue
		}
		if !os.IsNotExist(err) {
			return err
		}
		missing = append(missing, group)
		for _, asset := range group.files {
			progress.Total += asset.size
		}
	}
	if len(missing) == 0 {
		return ctx.Err()
	}
	if ui.Confirm == nil || !ui.Confirm(ctx, progress.Total) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return ErrDownloadDeclined
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	report := func() {
		if ui.Progress != nil {
			ui.Progress(progress)
		}
	}
	report()
	var transferTime time.Duration
	for _, group := range missing {
		err := installGroup(ctx, root, group, func(asset downloadAsset, file *os.File) error {
			progress.Installing = false
			report()
			started := time.Now()
			last := started
			err := fetchAsset(ctx, client, asset, file, func(count int) {
				progress.Received += int64(count)
				now := time.Now()
				if now.Sub(last) >= 250*time.Millisecond {
					progress.BytesPerSecond = float64(progress.Received) / (transferTime + now.Sub(started)).Seconds()
					report()
					last = now
				}
			})
			transferTime += time.Since(started)
			progress.BytesPerSecond = float64(progress.Received) / transferTime.Seconds()
			progress.Installing = asset.kind != fileAsset
			report()
			return err
		})
		if err != nil {
			return err
		}
	}
	if ui.Completed != nil {
		ui.Completed()
	}
	return nil
}

func installGroup(ctx context.Context, root string, group assetGroup, fetch func(downloadAsset, *os.File) error) error {
	stage, err := os.MkdirTemp(root, ".piper-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, asset := range group.files {
		file, err := os.CreateTemp(stage, ".download-")
		if err != nil {
			return err
		}
		downloadErr := fetch(asset, file)
		closeErr := file.Close()
		if downloadErr != nil {
			return fmt.Errorf("%s: %w", asset.name, downloadErr)
		}
		if closeErr != nil {
			return closeErr
		}
		switch asset.kind {
		case fileAsset:
			err = os.Rename(file.Name(), filepath.Join(stage, asset.name))
		case pythonArchive:
			err = unpackPython(ctx, file.Name(), stage)
		case wheelArchive:
			err = unpackWheel(ctx, file.Name(), filepath.Join(stage, "python", "lib", "python3.12", "site-packages"))
		}
		if err != nil {
			return fmt.Errorf("install %s: %w", asset.name, err)
		}
		if asset.kind != fileAsset {
			if err := os.Remove(file.Name()); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	destination := filepath.Join(root, group.directory)
	if err := os.Rename(stage, destination); err != nil {
		// A concurrent process may have published a complete copy.
		if info, statErr := os.Stat(destination); statErr != nil || !info.IsDir() {
			return err
		}
	}
	return nil
}

type countedWriter func(int)

func (w countedWriter) Write(p []byte) (int, error) {
	w(len(p))
	return len(p), nil
}

func fetchAsset(ctx context.Context, client *http.Client, asset downloadAsset, file *os.File, progress countedWriter) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.url, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned HTTP %d", response.StatusCode)
	}
	hash := sha256.New()
	reader := io.LimitReader(response.Body, asset.size)
	if n, err := io.Copy(io.MultiWriter(file, hash, progress), reader); err != nil {
		return err
	} else if n != asset.size || fmt.Sprintf("%x", hash.Sum(nil)) != asset.digest {
		return fmt.Errorf("download size or SHA-256 mismatch")
	}
	var extra [1]byte
	if n, err := io.ReadFull(response.Body, extra[:]); n != 0 || err != io.EOF {
		if n != 0 {
			return fmt.Errorf("download exceeds expected size")
		}
		return err
	}
	return nil
}
