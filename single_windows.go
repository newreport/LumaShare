//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

const errorAlreadyExists = syscall.Errno(183)

func acquireSingleInstance(name string) (release func(), already bool, err error) {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	createMutex := kernel32.NewProc("CreateMutexW")
	closeHandle := kernel32.NewProc("CloseHandle")
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, err
	}
	handle, _, callErr := createMutex.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if handle == 0 {
		return nil, false, callErr
	}
	if callErr == errorAlreadyExists {
		_, _, _ = closeHandle.Call(handle)
		return func() {}, true, nil
	}
	return func() {
		_, _, _ = closeHandle.Call(handle)
	}, false, nil
}
