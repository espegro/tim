package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSavedTheme(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	if got := savedTheme(); got != "classic" {
		t.Fatalf("first launch: %q", got)
	}
	for _, name := range []string{"amber", "dusk", "classic"} {
		if err := savePreference("theme", name); err != nil {
			t.Fatal(err)
		}
		if got := savedTheme(); got != name {
			t.Fatalf("loaded %q, want %q", got, name)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "tim", "theme"), []byte("unknown"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := savedTheme(); got != "classic" {
		t.Fatalf("invalid config: %q", got)
	}
}

func TestClockAndThemePreferences(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if savedLocalClock() {
		t.Fatal("expected UTC on first launch")
	}
	var m model
	m.handleKey("L")
	m.handleKey("t")
	if !savedLocalClock() || savedTheme() != themes[1].name {
		t.Fatal("clock or theme was not saved")
	}
	// Simulate a new session with a temporary classic theme.
	var next model
	next.localClock = savedLocalClock()
	next.handleKey("l")
	if savedLocalClock() || savedTheme() != themes[1].name {
		t.Fatal("switching back to UTC should preserve saved theme")
	}
	if err := savePreference("clock", "unknown"); err != nil {
		t.Fatal(err)
	}
	if savedLocalClock() {
		t.Fatal("invalid clock should fall back to UTC")
	}
}
