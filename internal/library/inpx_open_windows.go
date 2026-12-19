package library

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func openINPXRelative(ctx context.Context, root, name string) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fullPath := filepath.Join(root, filepath.FromSlash(name))
	if name == "" || strings.IndexByte(name, 0) >= 0 {
		return nil, inpxOpenError(fullPath, syscall.EINVAL)
	}
	parts := strings.Split(name, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\:\x00") {
			return nil, inpxOpenError(fullPath, syscall.EINVAL)
		}
		if !inpxWindowsNameFits(part) {
			return nil, inpxOpenError(fullPath, syscall.ENAMETOOLONG)
		}
	}

	rootFile, err := os.Open(root)
	if err != nil {
		if rootFile != nil {
			rootFile.Close()
		}
		return nil, inpxOpenError(fullPath, err)
	}
	defer rootFile.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	parent := windows.Handle(rootFile.Fd())
	var directories []windows.Handle
	defer func() {
		for index := len(directories) - 1; index >= 0; index-- {
			windows.CloseHandle(directories[index])
		}
	}()
	for index, part := range parts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		objectName, err := windows.NewNTUnicodeString(part)
		if err != nil {
			return nil, inpxOpenError(fullPath, err)
		}
		attributes := windows.OBJECT_ATTRIBUTES{
			Length:        uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
			RootDirectory: parent,
			ObjectName:    objectName,
			Attributes:    windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
		}
		options := uint32(windows.FILE_SYNCHRONOUS_IO_NONALERT)
		if index < len(parts)-1 {
			options |= windows.FILE_DIRECTORY_FILE
		} else {
			options |= windows.FILE_NON_DIRECTORY_FILE
		}
		var handle windows.Handle
		var statusBlock windows.IO_STATUS_BLOCK
		err = windows.NtCreateFile(
			&handle,
			uint32(windows.FILE_GENERIC_READ),
			&attributes,
			&statusBlock,
			nil,
			windows.FILE_ATTRIBUTE_NORMAL,
			uint32(windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE),
			windows.FILE_OPEN,
			options,
			0,
			0,
		)
		if contextErr := ctx.Err(); contextErr != nil {
			if err == nil {
				windows.CloseHandle(handle)
			}
			return nil, contextErr
		}
		if err != nil {
			return nil, inpxOpenError(fullPath, mapINPXNTStatus(err))
		}
		if index < len(parts)-1 {
			directories = append(directories, handle)
			parent = handle
			continue
		}
		if err := ctx.Err(); err != nil {
			windows.CloseHandle(handle)
			return nil, err
		}
		file := os.NewFile(uintptr(handle), fullPath)
		if file == nil {
			windows.CloseHandle(handle)
			return nil, inpxOpenError(fullPath, syscall.EINVAL)
		}
		return file, nil
	}
	return nil, inpxOpenError(fullPath, syscall.EINVAL)
}

func mapINPXNTStatus(err error) error {
	if status, ok := err.(windows.NTStatus); ok {
		return status.Errno()
	}
	return err
}
