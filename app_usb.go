//go:build windows || integration

package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	vault "usb-sync/usbVault"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// A drive letter alone is not a device identity. A registry replacement,
// an additional USB drive or a volume change invalidates pending plans.
type medium struct {
	Root     string
	Serial   uint32
	Multiple bool
	Header   vault.Header
	Status   string
}

func observe(root string, serial uint32) medium {
	m := medium{Root: root, Serial: serial}
	if root == "" {
		return m
	}
	path := filepath.Join(root, vault.VaultFileName)
	if hdr, err := vault.ReadHeader(path); err == nil {
		m.Header = hdr
		m.Status = "registered"
	} else if os.IsNotExist(err) {
		m.Status = "new"
	} else {
		m.Status = "invalid"
	}
	return m
}

func (a *App) poll(force bool) {
	a.mediaMu.Lock()
	defer a.mediaMu.Unlock()
	current := a.probe()
	if !force && current == a.media {
		return
	}
	if current != a.media {
		a.usbConnected.Store(false)
		a.abortActiveTask()
	}
	a.media = current
	state := a.evaluateUSBAuthState(current)
	a.mu.Lock()
	a.authState = state
	a.mu.Unlock()
	a.usbConnected.Store(state.Connected && !current.Multiple)
	if a.notify != nil {
		a.notify(state)
	}
}

func (a *App) watchUSB(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.poll(false)
		}
	}
}

func (a *App) startWatching(ctx context.Context) {
	a.probe = detectMedia
	a.notify = func(s USBAuthState) { runtime.EventsEmit(ctx, usbAuthEventName, s) }
	watchCtx, cancel := context.WithCancel(ctx)
	a.cancelWatch = cancel
	a.poll(true)
	go a.watchUSB(watchCtx, 900*time.Millisecond)
}

func (a *App) IsUSBConnected() bool { return a.usbConnected.Load() }
