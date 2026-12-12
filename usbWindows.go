//go:build windows

package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	pcModel "usb-sync/pcStorage"
)

const (
	driveRemovable = 2 // DRIVE_REMOVABLE
	driveFixed     = 3 // DRIVE_FIXED

	ioctlStorageQueryProperty = 0x002D1400
	busTypeUsb                = 7
)

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	procGetDriveType    = kernel32.NewProc("GetDriveTypeW")
	procCreateFileW     = kernel32.NewProc("CreateFileW")
	procDeviceIoControl = kernel32.NewProc("DeviceIoControl")
	procCloseHandle     = kernel32.NewProc("CloseHandle")
)

type storagePropertyQuery struct {
	PropertyID uint32
	QueryType  uint32
	Additional [1]byte
}

type storageDescriptorHeader struct {
	Version uint32
	Size    uint32
}

type storageDeviceDescriptor struct {
	Version               uint32
	Size                  uint32
	DeviceType            byte
	DeviceTypeModifier    byte
	RemovableMedia        byte
	CommandQueueing       byte
	VendorIdOffset        uint32
	ProductIdOffset       uint32
	ProductRevisionOffset uint32
	SerialNumberOffset    uint32
	BusType               uint32
	RawPropertiesLength   uint32
}

func getDriveType(rootPath string) uintptr {
	ptr, err := syscall.UTF16PtrFromString(rootPath)
	if err != nil {
		return 0
	}
	ret, _, _ := procGetDriveType.Call(uintptr(unsafe.Pointer(ptr)))
	return ret
}

// isUSBDrive проверяет, подключён ли том по шине USB (работает даже для флешек с типом DRIVE_FIXED).
func isUSBDrive(letter rune) bool {
	root := fmt.Sprintf("%c:\\", letter)
	dt := getDriveType(root)
	if dt != driveRemovable && dt != driveFixed {
		return false
	}

	// Открываем том вида \\.\E:
	volPath, err := syscall.UTF16PtrFromString(fmt.Sprintf(`\\.\%c:`, letter))
	if err != nil {
		return dt == driveRemovable
	}

	handle, _, _ := procCreateFileW.Call(
		uintptr(unsafe.Pointer(volPath)),
		0, // без прав чтения/записи — достаточно для запроса свойств устройства
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		0,
		syscall.OPEN_EXISTING,
		0,
		0,
	)
	if handle == uintptr(syscall.InvalidHandle) || handle == 0 {
		return dt == driveRemovable
	}
	defer procCloseHandle.Call(handle)

	query := storagePropertyQuery{
		PropertyID: 0, // StorageDeviceProperty
		QueryType:  0, // PropertyStandardQuery
	}
	var desc storageDeviceDescriptor
	var bytesReturned uint32

	ok, _, _ := procDeviceIoControl.Call(
		handle,
		ioctlStorageQueryProperty,
		uintptr(unsafe.Pointer(&query)),
		uintptr(unsafe.Sizeof(query)),
		uintptr(unsafe.Pointer(&desc)),
		uintptr(unsafe.Sizeof(desc)),
		uintptr(unsafe.Pointer(&bytesReturned)),
		0,
	)
	if ok == 0 {
		return dt == driveRemovable
	}

	return desc.BusType == busTypeUsb
}

func collectPCInfo() (*pcModel.PCInfo, error) { return pcModel.CollectPCInfo() }

func detectMedia() medium {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return medium{}
	}
	var root string
	for letter := 'A'; letter <= 'Z'; letter++ {
		if mask&(1<<(letter-'A')) == 0 || !isUSBDrive(letter) {
			continue
		}
		name := fmt.Sprintf("%c:\\", letter)
		if _, err := os.Stat(name); err != nil {
			continue
		}
		if root != "" {
			return medium{Multiple: true}
		}
		root = name
	}
	if root == "" {
		return medium{}
	}
	ptr, _ := windows.UTF16PtrFromString(root)
	var serial uint32
	if err := windows.GetVolumeInformation(ptr, nil, 0, &serial, nil, nil, nil, 0); err != nil {
		return medium{Root: root, Status: "invalid"}
	}
	return observe(root, serial)
}
