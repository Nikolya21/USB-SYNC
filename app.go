//go:build windows || integration

package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"usb-sync/folders"
	pcModel "usb-sync/pcStorage"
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

	mediaMu      sync.Mutex
	media        medium
	probe        func() medium
	notify       func(USBAuthState)
	chooseFolder func() (string, error)
	mu           sync.Mutex
	busy         bool
	cancelTask   context.CancelFunc
	prepared     *preparedSession
	currentPC    *pcModel.PCInfo
	authState    USBAuthState
}

func NewApp(folderStore *folders.TrackedFolderStore) *App {
	return &App{
		folderStore: folderStore,
		authState: USBAuthState{
			Status: "disconnected",
		},
	}
}

func (a *App) onStartup(ctx context.Context) {
	a.ctx = ctx

	if pc, err := collectPCInfo(); err == nil {
		a.mu.Lock()
		a.currentPC = pc
		a.mu.Unlock()
	} else {
		fmt.Printf("ошибка сбора информации о ПК: %v\n", err)
	}

	a.startWatching(ctx)
}

func (a *App) preventClose(_ context.Context) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.busy
}

func (a *App) onShutdown(ctx context.Context) {
	if a.cancelWatch != nil {
		a.cancelWatch()
	}
	a.abortActiveTask()
}
