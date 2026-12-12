//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"usb-sync/folders"
	pcModel "usb-sync/pcStorage"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var (
	ErrUSBDisconnected = errors.New("флешка не подключена")
	ErrOperationBusy   = errors.New("операция уже выполняется")
	ErrPCNotAuthorized = errors.New("текущий ПК не авторизован на этой флешке")
)

type App struct {
	ctx          context.Context
	cancelWatch  context.CancelFunc
	usbConnected atomic.Bool
	folderStore  *folders.TrackedFolderStore

	mu         sync.Mutex
	busy       bool
	cancelTask context.CancelFunc
	prepared   *preparedSession
	currentPC  *pcModel.PCInfo
	authState  USBAuthState
}

func NewApp(folderStore *folders.TrackedFolderStore) *App {
	return &App{
		folderStore: folderStore,
		authState: USBAuthState{
			Status: "disconnected",
		},
	}
}

func (a *App) OnStartup(ctx context.Context) {
	a.ctx = ctx

	if pc, err := pcModel.CollectPCInfo(); err == nil {
		a.mu.Lock()
		a.currentPC = pc
		a.mu.Unlock()
	} else {
		fmt.Printf("ошибка сбора информации о ПК: %v\n", err)
	}

	watchCtx, cancel := context.WithCancel(ctx)
	a.cancelWatch = cancel

	initial := detectUSB()
	a.usbConnected.Store(initial)
	runtime.EventsEmit(a.ctx, usbEventName, initial)
	a.refreshUSBAuthState(initial)

	go a.watchUSB(watchCtx, 400*time.Millisecond)
}

func (a *App) OnShutdown(ctx context.Context) {
	if a.cancelWatch != nil {
		a.cancelWatch()
	}
	a.abortActiveTask()
}
