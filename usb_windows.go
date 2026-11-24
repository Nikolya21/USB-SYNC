//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

const driveRemovable = 2 // DRIVE_REMOVABLE

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procGetDriveType = kernel32.NewProc("GetDriveTypeW")
)

func getDriveType(rootPath string) uintptr {
	ptr, err := syscall.UTF16PtrFromString(rootPath)
	if err != nil {
		return 0
	}
	ret, _, _ := procGetDriveType.Call(uintptr(unsafe.Pointer(ptr)))
	return ret
}

// detectUSB проверяет буквы дисков от A:\ до Z:\ и возвращает true,
// если хотя бы один том определен как DRIVE_REMOVABLE (2).
func detectUSB() bool {
	for letter := 'A'; letter <= 'Z'; letter++ {
		root := fmt.Sprintf("%c:\\", letter)
		if getDriveType(root) == driveRemovable {
			return true
		}
	}
	return false
}
