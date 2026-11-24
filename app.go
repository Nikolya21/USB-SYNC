//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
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

	mu         sync.Mutex
	busy       bool
	cancelTask context.CancelFunc
}

func NewApp() *App {
	return &App{}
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
