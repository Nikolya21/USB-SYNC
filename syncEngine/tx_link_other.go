//go:build !windows

package syncEngine

import (
	"io/fs"
	"os/exec"
)

func link(info fs.FileInfo) bool { return info.Mode()&fs.ModeSymlink != 0 }

func configurePlanner(*exec.Cmd) {}
