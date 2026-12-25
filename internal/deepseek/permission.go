package deepseek

import (
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"my-codex/internal/codex"
)

//go:embed permission.mjs
var permissionPlugin []byte

// Empty mode leaves the user's profile and the session's permissions untouched.
// 'native' explicitly restores the configured preset after a Yaha override.
func permissionMode(mode string, managed bool) (string, error) {
	switch mode {
	case "":
		if managed {
			return "native", nil
		}
		return "", nil
	case "read-only", "workspace-write", "danger-full-access":
		return mode, nil
	}
	return "", errors.New("不支持的 DeepSeek 权限模式")
}

func permissionPatch(mode, team string) (string, error) {
	dir, err := os.MkdirTemp("", "yaha-permissions-*")
	if err != nil {
		return "", err
	}
	plugin := filepath.Join(dir, "permission.mjs")
	patch, err := json.Marshal([]params{{"insert": []params{{"id": "yaha-permission", "name": plugin, "config": params{"mode": mode, "team": team}}}}})
	if err == nil {
		err = os.WriteFile(plugin, permissionPlugin, 0600)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "permission.yml"), patch, 0600)
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func (c *Client) verifyPermission(sid string) error {
	if c.mode == "" && c.team == "" {
		return nil
	}
	path := filepath.Join(c.permissionDir, "applied")
	data, err := os.ReadFile(path)
	os.Remove(path)
	var applied struct{ SessionID, Preset, Team string }
	if err != nil || json.Unmarshal(data, &applied) != nil || applied.SessionID != sid || applied.Team != c.team || (c.mode != "" && (applied.Preset == "" || c.mode != "native" && applied.Preset != c.mode)) {
		return errors.New("无法确认 DeepSeek 权限或团队协作状态，已停止发送。请检查 Harness 版本和权限预设")
	}
	return nil
}

func (c *Client) prepareMode(info codex.SessionInfo, requested string) (string, error) {
	mode, err := permissionMode(requested, info.DSHManaged)
	if err == nil && mode != "" && !info.DSHManaged {
		// Mark before applying an override, so even a crash between the switch and
		// the next turn cannot leave full access pinned when returning to defaults.
		err = c.history.save(info, func(i *codex.SessionInfo) { i.DSHManaged = true }, nil)
	}
	return mode, err
}
