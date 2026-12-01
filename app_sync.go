//go:build windows

package main

import (
	"context"
	"fmt"
	"time"
)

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
	if !a.GetUSBAuthState().Authorized {
		return ErrPCNotAuthorized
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
