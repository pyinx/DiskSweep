package cleaner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	"macos-diskclean/internal/rules"
	"macos-diskclean/internal/safety"
)

type stubProcs struct {
	names   map[string]bool
	bundles map[string]bool
}

func (s stubProcs) RunningNames() map[string]bool     { return s.names }
func (s stubProcs) RunningBundleIDs() map[string]bool { return s.bundles }

type stubPrivExec struct {
	err     error
	results []core.ItemResult
	called  int
}

func (s *stubPrivExec) Execute(m macos.PrivManifest) ([]core.ItemResult, error) {
	s.called++
	if s.err != nil {
		return nil, s.err
	}
	return s.results, nil
}

func writeNonEmptyFile(t *testing.T, p string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	buf := make([]byte, size)
	for i := range buf {
		buf[i] = 'A'
	}
	if err := os.WriteFile(p, buf, 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

// AC-CLEAN-01: safety tiers, default selection, orphan 60-day detection, manual hint, hard-blocked proxy
func TestCleanScanSafetyTiersAndOrphans(t *testing.T) {
	home := t.TempDir()
	appsDir := filepath.Join(home, "Applications")
	_ = os.MkdirAll(appsDir, 0o755)

	// 1. Safe cache (Chrome)
	chromeFile := filepath.Join(home, "Library", "Caches", "Google", "Chrome", "Default", "cache.bin")
	writeNonEmptyFile(t, chromeFile, 8192)

	// 2. Orphan cache (>60 days inactive)
	orphanDir := filepath.Join(home, "Library", "Caches", "com.oldvendor.ghostapp")
	writeNonEmptyFile(t, filepath.Join(orphanDir, "old.dat"), 8192)
	oldTime := time.Now().AddDate(0, 0, -90)
	_ = os.Chtimes(orphanDir, oldTime, oldTime)

	// 3. Manual hint (iOS backup >100 bytes for test rule)
	iosDir := filepath.Join(home, "Library", "Application Support", "MobileSync", "Backup", "device1")
	writeNonEmptyFile(t, filepath.Join(iosDir, "Manifest.db"), 8192)

	// 4. Hard-blocked proxy path (Clash)
	clashFile := filepath.Join(home, "Library", "Caches", "com.west2online.ClashX", "config.yaml")
	writeNonEmptyFile(t, clashFile, 4096)

	ws, _ := safety.NewWhitelistStore(home, filepath.Join(home, "wl.json"))
	guard := safety.NewGuard(home, ws, stubProcs{})

	eng := &Engine{
		HomeDir: home,
		AppDirs: []string{appsDir},
		Guard:   guard,
		Rules: []rules.CleanRule{
			{
				ID:       "browser-chrome",
				Category: "浏览器缓存",
				Name:     "Chrome 缓存",
				Paths:    []string{"~/Library/Caches/Google/Chrome/*"},
				Safety:   core.SafetySafe,
			},
			{
				ID:       "user-caches",
				Category: "用户基础缓存与日志",
				Name:     "用户缓存",
				Paths:    []string{"~/Library/Caches/com.west2online.ClashX"},
				Safety:   core.SafetySafe,
			},
			{
				ID:       "manual-ios",
				Category: "仅提示项（需手动处理）",
				Name:     "iOS 本地备份",
				Paths:    []string{"~/Library/Application Support/MobileSync/Backup"},
				MinBytes: 1024,
				Safety:   core.SafetyManual,
			},
		},
		Now: time.Now,
	}

	res, err := eng.Scan(context.Background(), nil)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	var sawSafe, sawOrphan, sawManual, sawClash bool
	for _, g := range res.Groups {
		for _, it := range g.Items {
			switch it.RuleID {
			case "browser-chrome":
				sawSafe = true
				if !it.Selected || it.Safety != core.SafetySafe {
					t.Fatalf("expected Chrome cache safe & selected, got %+v", it)
				}
			case "orphan-app-data":
				sawOrphan = true
				if it.Selected || it.Safety != core.SafetyReview {
					t.Fatalf("expected orphan item review & unselected, got %+v", it)
				}
			case "manual-ios":
				sawManual = true
				if it.Selected || it.Safety != core.SafetyManual {
					t.Fatalf("expected iOS backup manual & unselected, got %+v", it)
				}
			}
			if it.Path == filepath.Join(home, "Library", "Caches", "com.west2online.ClashX") {
				sawClash = true
			}
		}
	}
	if !sawSafe || !sawOrphan || !sawManual {
		t.Fatalf("missing expected items: safe=%v orphan=%v manual=%v", sawSafe, sawOrphan, sawManual)
	}
	if sawClash {
		t.Fatalf("hard-blocked Clash path must never appear in clean list")
	}
}

// AC-CLEAN-02 & AC-CLEAN-03 & AC-CLEAN-04: running process skip, admin denial graceful degrade, whitelist loop
func TestCleanExecuteRunningSkipAdminDegradeAndWhitelist(t *testing.T) {
	home := t.TempDir()
	safePath := filepath.Join(home, "Library", "Caches", "com.demo.safe")
	runningPath := filepath.Join(home, "Library", "Caches", "com.demo.running")
	whitelistedPath := filepath.Join(home, "Library", "Caches", "com.demo.keepme")
	sysPath := filepath.Join(home, "fake-sys-cache")

	writeNonEmptyFile(t, filepath.Join(safePath, "a.bin"), 4096)
	writeNonEmptyFile(t, filepath.Join(runningPath, "b.bin"), 4096)
	writeNonEmptyFile(t, filepath.Join(whitelistedPath, "c.bin"), 4096)
	writeNonEmptyFile(t, filepath.Join(sysPath, "d.bin"), 4096)

	ws, _ := safety.NewWhitelistStore(home, filepath.Join(home, "wl.json"))
	if err := ws.Add(whitelistedPath, safety.SourceCleanView); err != nil {
		t.Fatalf("whitelist add: %v", err)
	}

	guard := safety.NewGuard(home, ws, stubProcs{
		names:   map[string]bool{"demoapp": true},
		bundles: map[string]bool{"com.demo.running": true},
	})
	priv := &stubPrivExec{err: macos.ErrAuthCancelled}

	eng := &Engine{
		HomeDir:  home,
		Guard:    guard,
		PrivExec: priv,
		Now:      time.Now,
	}

	items := []CleanItem{
		{ID: "1", Name: "Safe", Path: safePath, Bytes: 4096, Safety: core.SafetySafe, Selected: true},
		{ID: "2", Name: "Running", Path: runningPath, Bytes: 4096, Safety: core.SafetySafe, OwnerProcs: []string{"DemoApp"}, Selected: true},
		{ID: "3", Name: "Whitelisted", Path: whitelistedPath, Bytes: 4096, Safety: core.SafetySafe, Selected: true},
		{ID: "4", Name: "SystemCache", Path: sysPath, Bytes: 4096, Safety: core.SafetySafe, NeedsAdmin: true, Selected: true},
	}

	sum := eng.Execute(context.Background(), items, nil)

	if len(sum.Cleaned) != 1 || sum.Cleaned[0].ID != "1" || sum.FreedBytes != 4096 {
		t.Fatalf("expected only safe item cleaned with 4096 freed, got %+v", sum)
	}
	if _, err := os.Stat(safePath); !os.IsNotExist(err) {
		t.Fatalf("expected safePath deleted")
	}

	// Running & Whitelisted must remain untouched and appear in Skipped with accurate reasons
	if _, err := os.Stat(runningPath); err != nil {
		t.Fatalf("runningPath should be preserved: %v", err)
	}
	if _, err := os.Stat(whitelistedPath); err != nil {
		t.Fatalf("whitelistedPath should be preserved: %v", err)
	}
	if len(sum.Skipped) != 2 {
		t.Fatalf("expected 2 skipped items (running + whitelisted), got %+v", sum.Skipped)
	}

	// System item failed gracefully when admin prompt cancelled
	if len(sum.Failed) != 1 || sum.Failed[0].Reason != core.ReasonAdminRequired {
		t.Fatalf("expected 1 failed system item with ReasonAdminRequired, got %+v", sum.Failed)
	}
	if _, err := os.Stat(sysPath); err != nil {
		t.Fatalf("sysPath should remain intact on cancelled admin auth: %v", err)
	}
}
