//go:build windows || integration

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	engine "usb-sync/syncEngine"
)

// SelfCheck never uses the production folder store, registry or USB discovery.
// The caller supplies the path to the exact companion binary to be shipped.
func selfCheck(ctx context.Context, exe string) error {
	root, err := os.MkdirTemp("", "usb-sync-test-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	folder := func(name string) string { return filepath.Join(root, name) }
	usb := folder("USB")
	a := engine.Paths{Local: folder("ПК-1"), USB: usb, Base: folder("state-a/base.bin")}
	b := engine.Paths{Local: folder("ПК-2"), USB: usb, Base: folder("state-b/base.bin")}
	for _, dir := range []string{usb, a.Local, b.Local, filepath.Join(a.Local, "пусто")} {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	put := func(p engine.Paths, name, content string) error {
		return os.WriteFile(filepath.Join(p.Local, name), []byte(content), 0600)
	}
	prepare := func(p engine.Paths) (*engine.PreparedSync, error) {
		return engine.PrepareSync(ctx, p.Local, p.USB, p.Base, exe)
	}
	run := func(p engine.Paths, want uint32) error {
		plan, err := prepare(p)
		if err != nil {
			return err
		}
		summary, err := engine.Inspect(ctx, p, plan)
		if err != nil {
			return err
		}
		if summary.Deletes != 0 {
			return errors.New("неожиданное удаление")
		}
		result, err := engine.Apply(ctx, p, plan, false, nil)
		if err != nil {
			return err
		}
		if result.Revision != want || result.Warning != "" {
			return fmt.Errorf("ожидалась ревизия %d, получена %d. %s", want, result.Revision, result.Warning)
		}
		return nil
	}
	if err := put(a, "a.txt", "A0"); err != nil {
		return err
	}
	if err := put(a, "b.txt", "B0"); err != nil {
		return err
	}
	for _, p := range []engine.Paths{a, b} {
		if err := engine.InitializeBaseManifest(ctx, p.Local, usb, p.Base); err != nil {
			return err
		}
		if err := run(p, 2); err != nil {
			return err
		}
	}
	if err := put(a, "a.txt", "A1"); err != nil {
		return err
	}
	if err := put(b, "b.txt", "B1"); err != nil {
		return err
	}
	if err := run(a, 3); err != nil {
		return err
	}
	if err := run(b, 4); err != nil {
		return err
	}
	if err := run(a, 4); err != nil {
		return err
	}
	if err := run(a, 4); err != nil {
		return err
	}
	for _, dir := range []string{a.Local, b.Local, usb} {
		for name, want := range map[string]string{"a.txt": "A1", "b.txt": "B1"} {
			got, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return err
			}
			if string(got) != want {
				return fmt.Errorf("неверное содержимое %s", name)
			}
		}
		if info, err := os.Stat(filepath.Join(dir, "пусто")); err != nil || !info.IsDir() {
			return errors.New("потерян пустой каталог")
		}
	}
	if err := put(a, "a.txt", "C1"); err != nil {
		return err
	}
	if err := put(b, "a.txt", "C2"); err != nil {
		return err
	}
	if err := run(a, 5); err != nil {
		return err
	}
	blocked, err := prepare(b)
	if err != nil {
		return err
	}
	if len(blocked.Plan.Conflicts) != 1 || len(blocked.Plan.Operations) != 0 {
		return errors.New("пропущен конфликт")
	}
	return nil
}
