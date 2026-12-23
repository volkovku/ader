package tui

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clipboardUser32       = windows.NewLazySystemDLL("user32.dll")
	clipboardKernel32     = windows.NewLazySystemDLL("kernel32.dll")
	clipboardCreateWindow = clipboardUser32.NewProc("CreateWindowExW")
	clipboardDestroy      = clipboardUser32.NewProc("DestroyWindow")
	clipboardOpen         = clipboardUser32.NewProc("OpenClipboard")
	clipboardClose        = clipboardUser32.NewProc("CloseClipboard")
	clipboardEmpty        = clipboardUser32.NewProc("EmptyClipboard")
	clipboardSetData      = clipboardUser32.NewProc("SetClipboardData")
	clipboardAlloc        = clipboardKernel32.NewProc("GlobalAlloc")
	clipboardFree         = clipboardKernel32.NewProc("GlobalFree")
	clipboardLock         = clipboardKernel32.NewProc("GlobalLock")
	clipboardUnlock       = clipboardKernel32.NewProc("GlobalUnlock")
	clipboardMoveMemory   = windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlMoveMemory")
)

func writeSystemClipboard(text string) error {
	value, err := windowsClipboardUTF16(text)
	if err != nil {
		return err
	}
	const gmemMoveable, cfUnicodeText = 0x0002, 13
	size := uintptr(len(value)) * unsafe.Sizeof(value[0])
	handle, _, err := clipboardAlloc.Call(gmemMoveable, size)
	if handle == 0 {
		return err
	}
	defer func() {
		if handle != 0 {
			clipboardFree.Call(handle)
		}
	}()
	address, _, err := clipboardLock.Call(handle)
	if address == 0 {
		return err
	}
	clipboardMoveMemory.Call(address, uintptr(unsafe.Pointer(&value[0])), size)
	clipboardUnlock.Call(handle)

	// EmptyClipboard and SetClipboardData require an owner window. The
	// message-only window and all clipboard calls must use the same OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const hwndMessage = ^uintptr(2) // -3
	class := windows.StringToUTF16Ptr("STATIC")
	window, _, err := clipboardCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, 0, 0)
	if window == 0 {
		return err
	}
	defer clipboardDestroy.Call(window)
	if ok, _, err := clipboardOpen.Call(window); ok == 0 {
		return err
	}
	defer clipboardClose.Call()
	if ok, _, err := clipboardEmpty.Call(); ok == 0 {
		return err
	}
	if ok, _, err := clipboardSetData.Call(cfUnicodeText, handle); ok == 0 {
		return err
	}
	handle = 0 // The system owns the data.
	return nil
}
