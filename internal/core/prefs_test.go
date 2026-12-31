package core

import (
	"path/filepath"
	"testing"
)

func TestPreferencesLoadSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "preferences.json")

	// Missing file defaults to ThemeSystem
	if got := LoadPreferences(p); got.Theme != ThemeSystem {
		t.Fatalf("expected default ThemeSystem, got %q", got.Theme)
	}

	// Save Dark -> Reload Dark
	if err := SavePreferences(p, Preferences{Theme: ThemeDark}); err != nil {
		t.Fatalf("SavePreferences dark: %v", err)
	}
	if got := LoadPreferences(p); got.Theme != ThemeDark {
		t.Fatalf("expected ThemeDark, got %q", got.Theme)
	}

	// Save Light -> Reload Light
	if err := SavePreferences(p, Preferences{Theme: ThemeLight}); err != nil {
		t.Fatalf("SavePreferences light: %v", err)
	}
	if got := LoadPreferences(p); got.Theme != ThemeLight {
		t.Fatalf("expected ThemeLight, got %q", got.Theme)
	}

	// Unknown value normalizes to ThemeSystem
	if got := NormalizeThemeMode("neon"); got != ThemeSystem {
		t.Fatalf("expected ThemeSystem fallback, got %q", got)
	}
}
