package safety

import (
	"os"
	"path/filepath"
	"testing"

	"macos-diskclean/internal/core"
)

type fakeProcInspector struct {
	names   map[string]bool
	bundles map[string]bool
}

func (f fakeProcInspector) RunningNames() map[string]bool     { return f.names }
func (f fakeProcInspector) RunningBundleIDs() map[string]bool { return f.bundles }

func TestWhitelistValidationAndMatching(t *testing.T) {
	home := t.TempDir()
	cfg := filepath.Join(home, ".config", "macos-diskclean", "whitelist.json")
	ws, err := NewWhitelistStore(home, cfg)
	if err != nil {
		t.Fatalf("NewWhitelistStore: %v", err)
	}

	// AC-SETTINGS-01: reject overly broad rules
	for _, bad := range []string{"", " ", "/", "/*", "~", "~/", "~/*", "*", home} {
		if err := ws.Add(bad, SourceManual); err == nil {
			t.Fatalf("expected error for overly broad pattern %q", bad)
		}
	}

	keepPath := filepath.Join(home, "Library", "Caches", "com.example.keepme")
	if err := ws.Add(keepPath, SourceManual); err != nil {
		t.Fatalf("Add valid path failed: %v", err)
	}
	if !ws.Matches(keepPath) || !ws.Matches(filepath.Join(keepPath, "sub.dat")) {
		t.Fatalf("expected %s and its children to match whitelist", keepPath)
	}

	// Reload from disk to verify persistence
	ws2, err := NewWhitelistStore(home, cfg)
	if err != nil {
		t.Fatalf("reload WhitelistStore: %v", err)
	}
	if !ws2.Matches(keepPath) {
		t.Fatalf("expected persisted whitelist to match %s", keepPath)
	}

	if err := ws2.Remove(keepPath); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if ws2.Matches(keepPath) {
		t.Fatalf("expected removed path to stop matching")
	}
}

func TestGuardSafetyInvariants(t *testing.T) {
	home := t.TempDir()
	ws, _ := NewWhitelistStore(home, filepath.Join(home, "wl.json"))
	g := NewGuard(home, ws, fakeProcInspector{
		names:   map[string]bool{"xcode": true},
		bundles: map[string]bool{"com.apple.dt.xcode": true},
	})

	// Hard-blocked proxy & password manager paths in Clean mode
	for _, p := range []string{
		filepath.Join(home, "Library", "Caches", "com.west2online.ClashX"),
		filepath.Join(home, "Library", "Caches", "com.nssurge.surge-mac"),
		filepath.Join(home, "Library", "Caches", "mihomo"),
		filepath.Join(home, "Library", "Caches", "com.1password.1password"),
		filepath.Join(home, "Library", "Developer", "Xcode", "Archives", "MyApp.xcarchive"),
	} {
		reason, err := g.Validate(p, ModeClean)
		if err == nil || reason != core.ReasonProtected {
			t.Fatalf("expected %s to be hard-protected in clean mode, got reason=%q err=%v", p, reason, err)
		}
	}

	// Protected top-level directories in AnalyzeTrash mode (AC-ANALYZE-02)
	for _, p := range []string{"/", "/Applications", "/Library", "/System", home, filepath.Join(home, "Library"), filepath.Join(home, "Documents")} {
		reason, err := g.Validate(p, ModeAnalyzeTrash)
		if err == nil || reason != core.ReasonProtectedTopDir {
			t.Fatalf("expected top dir %s to be rejected, got reason=%q err=%v", p, reason, err)
		}
	}

	// Permanent delete in Analyzer only allowed inside ~/.Trash
	outside := filepath.Join(home, "Downloads", "foo.zip")
	if _, err := g.Validate(outside, ModeAnalyzePermDel); err == nil {
		t.Fatalf("expected permanent delete outside ~/.Trash to fail")
	}
	insideTrash := filepath.Join(home, ".Trash", "foo.zip")
	if _, err := g.Validate(insideTrash, ModeAnalyzePermDel); err != nil {
		t.Fatalf("expected permanent delete inside ~/.Trash to succeed, got %v", err)
	}

	// Symlink escape into /System must be blocked
	linkPath := filepath.Join(home, "Downloads", "evil-link")
	_ = os.MkdirAll(filepath.Dir(linkPath), 0o755)
	if err := os.Symlink("/System", linkPath); err == nil {
		if _, err := g.Validate(linkPath, ModeClean); err == nil {
			t.Fatalf("expected symlink to /System to be blocked")
		}
	}

	// Running process detection
	if owner, ok := g.IsAnyOwnerRunning([]string{"Xcode"}); !ok || owner != "Xcode" {
		t.Fatalf("expected Xcode to be detected as running")
	}
}
