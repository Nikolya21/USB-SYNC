//go:build windows

package main

import (
	"context"
	"fmt"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const usbEventName = "usb:status"

func (a *App) IsUSBConnected() bool {
	return a.usbConnected.Load()
}

func (a *App) watchUSB(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current := detectUSB()
			prev := a.usbConnected.Swap(current)

			if current != prev {
				if !current {
					a.abortActiveTask()
				}
				if a.ctx != nil {
					runtime.EventsEmit(a.ctx, usbEventName, current)
				}
				a.refreshUSBAuthState(current)
			}
		}
	}
}

func findRemovableDriveRoot() (string, bool) {
	for letter := 'A'; letter <= 'Z'; letter++ {
		if isUSBDrive(letter) {
			return fmt.Sprintf("%c:\\", letter), true
		}
	}
	return "", false
}
