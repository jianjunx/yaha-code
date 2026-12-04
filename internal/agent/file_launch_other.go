//go:build !windows

package agent

import (
	"os/exec"
	"path/filepath"
	"runtime"
)

func launchFile(path string, reveal bool) error {
	if runtime.GOOS == "darwin" {
		if reveal {
			return exec.Command("open", "-R", path).Start()
		}
		return exec.Command("open", path).Start()
	}
	if reveal {
		path = filepath.Dir(path)
	}
	return exec.Command("xdg-open", path).Start()
}
