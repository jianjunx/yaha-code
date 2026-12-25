package deepseek

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPermissionOverrides(t *testing.T) {
	for _, mode := range []string{"read-only", "workspace-write", "danger-full-access", ""} {
		if got, err := permissionMode(mode, false); err != nil || got != mode {
			t.Fatal(got, err)
		}
	}
	if got, err := permissionMode("", true); err != nil || got != "native" {
		t.Fatal(got, err)
	}
	if _, err := permissionMode("bypassPermissions", false); err == nil {
		t.Fatal("accepted foreign mode")
	}
	c := &Client{mode: "read-only", permissionDir: t.TempDir()}
	if c.verifyPermission("sid") == nil {
		t.Fatal("accepted missing receipt")
	}
	for _, data := range []string{`{"sessionId":"other","preset":"read-only"}`, `{"sessionId":"sid","preset":"danger-full-access"}`} {
		if err := os.WriteFile(filepath.Join(c.permissionDir, "applied"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if c.verifyPermission("sid") == nil {
			t.Fatal("accepted mismatched permission")
		}
	}
}
