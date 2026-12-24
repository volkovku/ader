//go:build !linux && !windows

package bookexport

import "os"

func publishNew(temp, path string) error {
	return os.Link(temp, path)
}
