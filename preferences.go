package main

import (
	"os"
	"path/filepath"
	"strings"
)

func themeIndex(name string) int {
	for i, t := range themes {
		if t.name == name {
			return i
		}
	}
	return -1
}

func savedTheme() string {
	if name := readPreference("theme"); themeIndex(name) >= 0 {
		return name
	}
	return "classic"
}

func savedLocalClock() bool {
	return readPreference("clock") == "local"
}

func (m *model) handleKey(key string) {
	theme, local := m.themeIndex, m.localClock
	m.press(key)
	if m.themeIndex != theme {
		m.themeUnsaved = savePreference("theme", themes[m.themeIndex].name) != nil
	}
	if m.localClock != local {
		mode := "utc"
		if m.localClock {
			mode = "local"
		}
		m.clockUnsaved = savePreference("clock", mode) != nil
	}
}

func readPreference(key string) string {
	root, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(root, "tim", key))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func savePreference(key, value string) error {
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "tim")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+key+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(value + "\n")
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, key))
}
