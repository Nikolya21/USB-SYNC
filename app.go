//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	pcModel "usb-sync/pcStorage"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"usb-sync/folders"
	usbpassword "usb-sync/usbPassword"
)

var (
	ErrUSBDisconnected = errors.New("флешка не подключена")
	ErrOperationBusy   = errors.New("операция уже выполняется")
)

const usbEventName = "usb:status"

type App struct {
	ctx          context.Context
	cancelWatch  context.CancelFunc
	usbConnected atomic.Bool
	folderStore  *folders.TrackedFolderStore

	mu         sync.Mutex
	busy       bool
	cancelTask context.CancelFunc
	currentPC  *pcModel.PCInfo
}

func (a *App) getCurrentPC() *pcModel.PCInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.currentPC
}

func NewApp(folderStore *folders.TrackedFolderStore) *App {
	return &App{
		folderStore: folderStore,
	}
}

func (a *App) IsFolderLocked() bool {
	if a.folderStore == nil {
		return false
	}
	return a.folderStore.IsLocked()
}

func (a *App) LockInitialFolder(dirPath string) (string, error) {
	if a.folderStore == nil {
		return "", errors.New("folderStore не инициализирован")
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return a.folderStore.LockInitialFolder(baseCtx, dirPath)
}

func (a *App) OnStartup(ctx context.Context) {
	a.ctx = ctx

	watchCtx, cancel := context.WithCancel(ctx)
	a.cancelWatch = cancel

	initial := detectUSB()
	a.usbConnected.Store(initial)
	runtime.EventsEmit(a.ctx, usbEventName, initial)

	go a.watchUSB(watchCtx, 400*time.Millisecond)
}

func (a *App) OnShutdown(ctx context.Context) {
	if a.cancelWatch != nil {
		a.cancelWatch()
	}
	a.abortActiveTask()
}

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
			}
		}
	}
}

func (a *App) abortActiveTask() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancelTask != nil {
		a.cancelTask()
		a.cancelTask = nil
	}
}

func (a *App) runGuardedOperation(name string, work func(ctx context.Context) error) error {
	if !a.usbConnected.Load() {
		return ErrUSBDisconnected
	}

	a.mu.Lock()
	if a.busy {
		a.mu.Unlock()
		return ErrOperationBusy
	}
	taskCtx, cancel := context.WithCancel(a.ctx)
	a.busy = true
	a.cancelTask = cancel
	a.mu.Unlock()

	defer func() {
		cancel()
		a.mu.Lock()
		a.busy = false
		a.cancelTask = nil
		a.mu.Unlock()
	}()

	if !a.usbConnected.Load() {
		return ErrUSBDisconnected
	}

	fmt.Printf("Старт операции: %s\n", name)
	return work(taskCtx)
}

// PushData — кнопка «Влить данные»
func (a *App) PushData() error {
	return a.runGuardedOperation("Влить данные", func(ctx context.Context) error {
		// Сюда подставляешь реальную логику записи/отправки данных
		select {
		case <-time.After(1 * time.Second):
			if !a.usbConnected.Load() {
				return ErrUSBDisconnected
			}
			return nil
		case <-ctx.Done():
			return ErrUSBDisconnected
		}
	})
}

// PullData — кнопка «Получить»
func (a *App) PullData() error {
	return a.runGuardedOperation("Получить", func(ctx context.Context) error {
		// Сюда подставляешь реальную логику чтения/получения данных
		select {
		case <-time.After(1 * time.Second):
			if !a.usbConnected.Load() {
				return ErrUSBDisconnected
			}
			return nil
		case <-ctx.Done():
			return ErrUSBDisconnected
		}
	})
}

// InitVaultPassword вызывается из app.js при отправке формы нового пароля.
func (a *App) InitVaultPassword(password string) error {
	if strings.TrimSpace(password) == "" {
		return errors.New("пароль не может быть пустым")
	}
	if !a.usbConnected.Load() {
		return ErrUSBDisconnected
	}

	usbRoot, ok := findRemovableDriveRoot()
	if !ok {
		return ErrUSBDisconnected
	}

	blob, err := usbpassword.CreateVault(password, usbpassword.VaultPayload{Initialized: true})
	if err != nil {
		return err
	}

	vaultPath := filepath.Join(usbRoot, usbpassword.VaultFileName)
	return usbpassword.WriteFileAtomic(vaultPath, blob, 0o600)
}

func findRemovableDriveRoot() (string, bool) {
	for letter := 'A'; letter <= 'Z'; letter++ {
		root := fmt.Sprintf("%c:\\", letter)
		if getDriveType(root) == driveRemovable {
			return root, true
		}
	}
	return "", false
}
