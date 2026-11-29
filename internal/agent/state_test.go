package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The state lives under the app's name, and the name changed once. The
// window the user had has to come back with the new one.

// configDir is where the app keeps its state on this platform.
func configDir(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	// A pinned path is the test suite's own; the migration skips it.
	t.Setenv("YAHA_CODE_STATE", "")
	t.Setenv("MYCODEX_STATE", "")
	return filepath.Join(home, "Library", "Application Support")
}

func TestTheStateOfTheOldNameComesAlong(t *testing.T) {
	base := configDir(t)
	legacy := filepath.Join(base, legacyDir, "state.json")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(state{Theme: "dark", AutoSave: "delay", AutoSaveDelay: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	migrateState()

	data, err := os.ReadFile(statePath())
	if err != nil {
		t.Fatal(err)
	}
	var got state
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Theme != "dark" || got.AutoSave != "delay" || got.AutoSaveDelay != 1000 {
		t.Fatalf("the state of the old name did not come along: %+v", got)
	}
	// The old file stays where it is: nothing is thrown away.
	if _, err := os.Stat(legacy); err != nil {
		t.Fatal("the old state file should still be there")
	}
}

func TestTheStateOfTheNewNameIsKept(t *testing.T) {
	base := configDir(t)
	newPath := filepath.Join(base, stateDir, "state.json")
	if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(state{Theme: "light"})
	if err := os.WriteFile(newPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(base, legacyDir, "state.json")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte(`{"theme":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	migrateState()

	data, err := os.ReadFile(newPath)
	if err != nil {
		t.Fatal(err)
	}
	var got state
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Theme != "light" {
		t.Fatalf("the state of the new name was overwritten: %+v", got)
	}
}
