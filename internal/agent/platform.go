package agent

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
)

func primaryModifier() ui.Modifiers {
	if runtime.GOOS == "darwin" {
		return ui.Cmd
	}
	return ui.Ctrl
}

func shortcutLabel(label string) string {
	if runtime.GOOS == "darwin" {
		return label
	}
	label = strings.ReplaceAll(label, "⌘", "Ctrl+")
	label = strings.ReplaceAll(label, "⇧", "Shift+")
	return strings.ReplaceAll(label, "⌥", "Alt+")
}

func revealFileLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "在 Finder 中查看"
	case "windows":
		return "在文件资源管理器中查看"
	default:
		return "在文件管理器中查看"
	}
}
