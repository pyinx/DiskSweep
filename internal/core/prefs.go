package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// ThemeMode represents the user's chosen appearance preference.
type ThemeMode string

const (
	ThemeSystem ThemeMode = "system"
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
)

// NormalizeThemeMode ensures unknown/empty values safely fall back to ThemeSystem.
func NormalizeThemeMode(m ThemeMode) ThemeMode {
	switch ThemeMode(strings.ToLower(strings.TrimSpace(string(m)))) {
	case ThemeLight:
		return ThemeLight
	case ThemeDark:
		return ThemeDark
	default:
		return ThemeSystem
	}
}

// Preferences holds durable user UI preferences.
type Preferences struct {
	Theme ThemeMode `json:"theme"`
}

// DefaultPreferencesPath returns ~/.config/macos-diskclean/preferences.json.
func DefaultPreferencesPath(homeDir string) string {
	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}
	return filepath.Join(homeDir, ".config", "macos-diskclean", "preferences.json")
}

// LoadPreferences reads saved preferences or returns sensible defaults if missing/corrupt.
func LoadPreferences(path string) Preferences {
	def := Preferences{Theme: ThemeSystem}
	if path == "" {
		return def
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return def
	}
	var p Preferences
	if err := json.Unmarshal(raw, &p); err != nil {
		return def
	}
	p.Theme = NormalizeThemeMode(p.Theme)
	return p
}

// SavePreferences persists preferences atomically (write temp + rename).
func SavePreferences(path string, p Preferences) error {
	if path == "" {
		return nil
	}
	p.Theme = NormalizeThemeMode(p.Theme)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
