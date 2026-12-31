package cleaner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	"macos-diskclean/internal/safety"
)

func setModTime(t *testing.T, path string, mt time.Time) {
	t.Helper()
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatalf("chtimes %s: %v", path, err)
	}
}

func TestStaleProjectArtifactsPurgeAndActiveProtection(t *testing.T) {
	home := t.TempDir()
	wsDir := filepath.Join(home, "Documents", "git")

	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	oldTime := now.AddDate(0, 0, -30)
	recentTime := now.AddDate(0, 0, -2)

	// 1. Stale JS project (30 days old) with package.json + node_modules -> MUST be detected
	staleProj := filepath.Join(wsDir, "stale-web")
	staleNM := filepath.Join(staleProj, "node_modules")
	_ = os.MkdirAll(staleNM, 0o755)
	_ = os.WriteFile(filepath.Join(staleProj, "package.json"), []byte(`{"name":"stale-web"}`), 0o644)
	_ = os.WriteFile(filepath.Join(staleNM, "bundle.js"), make([]byte, 8192), 0o644)
	setModTime(t, filepath.Join(staleProj, "package.json"), oldTime)
	setModTime(t, staleProj, oldTime)

	// 2. Active Rust project (2 days old) with Cargo.toml + target -> MUST NOT be detected
	activeProj := filepath.Join(wsDir, "active-rust")
	activeTarget := filepath.Join(activeProj, "target")
	_ = os.MkdirAll(activeTarget, 0o755)
	_ = os.WriteFile(filepath.Join(activeProj, "Cargo.toml"), []byte(`[package]`), 0o644)
	_ = os.WriteFile(filepath.Join(activeTarget, "app.bin"), make([]byte, 8192), 0o644)
	setModTime(t, filepath.Join(activeProj, "Cargo.toml"), recentTime)
	setModTime(t, activeProj, recentTime)

	// 3. Stale ordinary folder named "build" WITHOUT any project manifest -> MUST NOT be detected
	docsDir := filepath.Join(wsDir, "notes-repo")
	fakeBuild := filepath.Join(docsDir, "build")
	_ = os.MkdirAll(fakeBuild, 0o755)
	_ = os.WriteFile(filepath.Join(fakeBuild, "plan.md"), make([]byte, 8192), 0o644)
	setModTime(t, fakeBuild, oldTime)
	setModTime(t, docsDir, oldTime)

	ws, err := safety.NewWhitelistStore(home, filepath.Join(home, "wl.json"))
	if err != nil {
		t.Fatal(err)
	}
	guard := safety.NewGuard(home, ws, nil)
	eng, err := NewEngine(home, guard, nil)
	if err != nil {
		t.Fatal(err)
	}
	eng.Now = func() time.Time { return now }
	eng.ProjectRoots = []string{wsDir}
	eng.MinArtifactBytes = 1024 // Lower threshold for unit test
	eng.ListSnapshots = func(context.Context) ([]macos.LocalSnapshot, error) { return nil, nil }
	eng.DiskUsageFn = func() (core.DiskUsage, error) { return core.DiskUsage{}, nil }

	items := eng.scanStaleProjectArtifacts(context.Background())
	if len(items) != 1 {
		t.Fatalf("expected exactly 1 stale project artifact, got %d: %+v", len(items), items)
	}
	got := items[0]
	if got.Path != staleNM {
		t.Errorf("expected path %s, got %s", staleNM, got.Path)
	}
	if got.Safety != core.SafetyReview || got.Selected {
		t.Errorf("stale artifact must be SafetyReview and unselected by default, got safety=%s selected=%v", got.Safety, got.Selected)
	}
	if !strings.Contains(got.Description, "30 天前") {
		t.Errorf("expected idle days description, got %q", got.Description)
	}
}

func TestWeChatAndDingTalkDatabaseHardProtectedWhileMediaScannable(t *testing.T) {
	home := t.TempDir()
	ws, _ := safety.NewWhitelistStore(home, filepath.Join(home, "wl.json"))
	guard := safety.NewGuard(home, ws, nil)

	// Databases MUST be hard-blocked by safety.Guard in ModeClean
	for _, dbPath := range []string{
		filepath.Join(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents/xwechat_files/acct1/db_storage/msg.db"),
		filepath.Join(home, "Library/Application Support/DingTalkMac/acct_v3/DBFiles/main.db"),
		filepath.Join(home, "Library/Application Support/DingTalkMac/acct_v3/UserStorage/session"),
	} {
		if reason, err := guard.Validate(dbPath, safety.ModeClean); err == nil {
			t.Errorf("expected chat database path %s to be hard-blocked, but Validate returned nil", dbPath)
		} else if reason != core.ReasonProtected {
			t.Errorf("expected ReasonProtected for %s, got %s", dbPath, reason)
		}
	}

	// Media/resource caches MUST be allowed for review cleanup
	for _, okPath := range []string{
		filepath.Join(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents/xwechat_files/acct1/msg/attach"),
		filepath.Join(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents/xwechat_files/acct1/msg/video"),
		filepath.Join(home, "Library/Application Support/DingTalkMac/acct_v3/resource_cache"),
		filepath.Join(home, "Library/Application Support/DingTalkMac/acct_v3/ImageFiles"),
	} {
		if reason, err := guard.Validate(okPath, safety.ModeClean); err != nil {
			t.Errorf("expected media cache path %s to pass Validate, got reason=%s err=%v", okPath, reason, err)
		}
	}
}

func TestTimeMachineSnapshotScanAndPrivilegedDelete(t *testing.T) {
	rawOut := `Snapshots for disk /:
com.apple.TimeMachine.2026-12-28-091500.local
com.apple.TimeMachine.2026-12-29-183045.local
`
	snaps := macos.ParseLocalSnapshotsOutput(rawOut)
	if len(snaps) != 2 || snaps[0].Timestamp != "2026-12-28-091500" || snaps[1].Timestamp != "2026-12-29-183045" {
		t.Fatalf("unexpected parsed snapshots: %+v", snaps)
	}
	if macos.IsValidSnapshotTimestamp("2026-12-29; rm -rf /") {
		t.Fatalf("shell injection timestamp must be rejected")
	}

	home := t.TempDir()
	ws, _ := safety.NewWhitelistStore(home, filepath.Join(home, "wl.json"))
	guard := safety.NewGuard(home, ws, nil)
	var gotManifest macos.PrivManifest
	stubPriv := snapshotPrivStub{
		fn: func(m macos.PrivManifest) ([]core.ItemResult, error) {
			gotManifest = m
			var out []core.ItemResult
			for _, tk := range m.Tasks {
				out = append(out, core.ItemResult{
					ID:     tk.ID,
					Name:   tk.Name,
					Path:   tk.Path,
					Status: core.StatusCleaned,
				})
			}
			return out, nil
		},
	}

	eng, err := NewEngine(home, guard, stubPriv)
	if err != nil {
		t.Fatal(err)
	}
	eng.ProjectRoots = []string{}
	eng.ListSnapshots = func(context.Context) ([]macos.LocalSnapshot, error) { return snaps, nil }
	eng.DiskUsageFn = func() (core.DiskUsage, error) {
		return core.DiskUsage{PurgeableBytes: 512 * 1024 * 1024}, nil
	}

	tmItems := eng.scanTimeMachineSnapshots(context.Background())
	if len(tmItems) != 2 {
		t.Fatalf("expected 2 TM snapshot items, got %d", len(tmItems))
	}
	purgeItems := eng.scanSystemDataPurgeable()
	if len(purgeItems) != 1 || purgeItems[0].Safety != core.SafetyManual {
		t.Fatalf("expected 1 manual Purgeable insight item, got %+v", purgeItems)
	}

	sum := eng.Execute(context.Background(), tmItems[:1], nil)
	if len(sum.Cleaned) != 1 || len(sum.Failed) != 0 {
		t.Fatalf("expected snapshot to be cleaned via PrivExec, got %+v", sum)
	}
	if len(gotManifest.Tasks) != 1 || gotManifest.Tasks[0].Action != macos.PrivActionDeleteSnapshot || gotManifest.Tasks[0].Path != "2026-12-28-091500" {
		t.Fatalf("unexpected privileged snapshot manifest: %+v", gotManifest.Tasks)
	}
}

type snapshotPrivStub struct {
	fn func(macos.PrivManifest) ([]core.ItemResult, error)
}

func (s snapshotPrivStub) Execute(m macos.PrivManifest) ([]core.ItemResult, error) {
	return s.fn(m)
}
