//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package library

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func openINPXRelative(ctx context.Context, root, name string) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fullPath := filepath.Join(root, filepath.FromSlash(name))
	if name == "" || strings.IndexByte(name, 0) >= 0 {
		return nil, inpxOpenError(fullPath, unix.EINVAL)
	}
	parts := strings.Split(name, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.IndexByte(part, 0) >= 0 {
			return nil, inpxOpenError(fullPath, unix.EINVAL)
		}
	}

	rootFD, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if contextErr := ctx.Err(); contextErr != nil {
		if err == nil {
			unix.Close(rootFD)
		}
		return nil, contextErr
	}
	if err != nil {
		return nil, inpxOpenError(fullPath, err)
	}
	defer unix.Close(rootFD)

	current := rootFD
	var directories []int
	defer func() {
		for index := len(directories) - 1; index >= 0; index-- {
			unix.Close(directories[index])
		}
	}()
	for index, part := range parts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC
		if index < len(parts)-1 {
			flags |= unix.O_DIRECTORY
		} else {
			flags |= unix.O_NONBLOCK
		}
		fd, err := unix.Openat(current, part, flags, 0)
		if contextErr := ctx.Err(); contextErr != nil {
			if err == nil {
				unix.Close(fd)
			}
			return nil, contextErr
		}
		if err != nil {
			return nil, inpxOpenError(fullPath, err)
		}
		if index < len(parts)-1 {
			directories = append(directories, fd)
			current = fd
			continue
		}
		if err := ctx.Err(); err != nil {
			unix.Close(fd)
			return nil, err
		}
		file := os.NewFile(uintptr(fd), fullPath)
		if file == nil {
			unix.Close(fd)
			return nil, inpxOpenError(fullPath, unix.EINVAL)
		}
		return file, nil
	}
	return nil, inpxOpenError(fullPath, unix.EINVAL)
}
