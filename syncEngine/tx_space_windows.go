//go:build windows

package syncEngine

import (
	"os"

	"golang.org/x/sys/windows"
)

func availableBytes(path string) (uint64, error) {
	if !os.IsPathSeparator(path[len(path)-1]) {
		path += "\\"
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var available uint64
	err = windows.GetDiskFreeSpaceEx(name, &available, nil, nil)
	return available, err
}
