package agent

import (
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func launchFile(path string, reveal bool) error {
	if reveal {
		return exec.Command("explorer.exe", "/select,", filepath.Clean(path)).Start()
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, file, nil, nil, windows.SW_SHOWNORMAL)
}
