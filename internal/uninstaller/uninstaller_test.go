package uninstaller

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	"macos-diskclean/internal/safety"
)

func createFakeApp(t *testing.T, dir, appFileName, bundleID, displayName string) string {
	t.Helper()
	appPath := filepath.Join(dir, appFileName)
	plistDir := filepath.Join(appPath, "Contents")
	if err := os.MkdirAll(plistDir, 0o755); err != nil {
		t.Fatalf("mkdir app: %v", err)
	}
	plistXML := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleIdentifier</key>
	<string>` + bundleID + `</string>
	<key>CFBundleDisplayName</key>
	<string>` + displayName + `</string>
</dict>
</plist>`
	if err := os.WriteFile(filepath.Join(plistDir, "Info.plist"), []byte(plistXML), 0o644); err != nil {
		t.Fatalf("write Info.plist: %v", err)
	}
	_ = os.WriteFile(filepath.Join(plistDir, "bin.dat"), make([]byte, 16384), 0o644)
	return appPath
}

type fakePriv struct {
	trashDir string
	err      error
}

func moveToTrashNoClobber(src, trashDir string) (string, error) {
	_ = os.MkdirAll(trashDir, 0o755)
	base := filepath.Base(src)
	dest := filepath.Join(trashDir, base)
	for i := 1; ; i++ {
		if _, err := os.Lstat(dest); os.IsNotExist(err) {
			break
		}
		dest = filepath.Join(trashDir, base+"_"+string(rune('0'+i)))
	}
	return dest, os.Rename(src, dest)
}

func (f fakePriv) Execute(m macos.PrivManifest) ([]core.ItemResult, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []core.ItemResult
	for _, tsk := range m.Tasks {
		dest, err := moveToTrashNoClobber(tsk.Path, f.trashDir)
		if err != nil {
			out = append(out, core.ItemResult{ID: tsk.ID, Path: tsk.Path, Status: core.StatusFailed, Reason: core.ReasonPermission})
			continue
		}
		out = append(out, core.ItemResult{ID: tsk.ID, Name: tsk.Name, Path: tsk.Path, Bytes: tsk.Bytes, Status: core.StatusTrashed, TrashPath: dest})
	}
	return out, nil
}

// AC-UNINSTALL-01, AC-UNINSTALL-02, AC-UNINSTALL-03
func TestUninstallerEndToEndSafety(t *testing.T) {
	home := t.TempDir()
	appsDir := filepath.Join(home, "Applications")
	sysLib := filepath.Join(home, "FakeSystemLibrary")
	trashDir := filepath.Join(home, ".Trash")
	_ = os.MkdirAll(appsDir, 0o755)
	_ = os.MkdirAll(sysLib, 0o755)
	_ = os.MkdirAll(trashDir, 0o755)

	// Install one built-in Apple app (must be shielded) and two third-party test apps
	createFakeApp(t, appsDir, "Safari.app", "com.apple.Safari", "Safari")
	app1Path := createFakeApp(t, appsDir, "TestTool.app", "com.demo.testtool", "TestTool")
	app2Path := createFakeApp(t, appsDir, "AdminApp.app", "com.demo.adminapp", "AdminApp")

	// Leftovers for TestTool (user pref + user cache + system support)
	pref1 := filepath.Join(home, "Library", "Preferences", "com.demo.testtool.plist")
	cache1 := filepath.Join(home, "Library", "Caches", "com.demo.testtool")
	sysSup1 := filepath.Join(sysLib, "Application Support", "com.demo.testtool")
	_ = os.MkdirAll(filepath.Dir(pref1), 0o755)
	_ = os.WriteFile(pref1, make([]byte, 4096), 0o644)
	_ = os.MkdirAll(cache1, 0o755)
	_ = os.WriteFile(filepath.Join(cache1, "c.dat"), make([]byte, 4096), 0o644)
	_ = os.MkdirAll(sysSup1, 0o755)
	_ = os.WriteFile(filepath.Join(sysSup1, "s.dat"), make([]byte, 4096), 0o644)

	// Leftovers for AdminApp
	pref2 := filepath.Join(home, "Library", "Preferences", "com.demo.adminapp.plist")
	_ = os.WriteFile(pref2, make([]byte, 4096), 0o644)

	ws, _ := safety.NewWhitelistStore(home, filepath.Join(home, "wl.json"))
	guard := safety.NewGuard(home, ws, nil)

	running := map[string]bool{"com.demo.testtool": true}
	gracefulCalled := false

	eng := &Engine{
		HomeDir:       home,
		AppDirs:       []string{appsDir},
		SystemLibRoot: sysLib,
		ReceiptsRoot:  filepath.Join(sysLib, "Receipts"),
		Guard:         guard,
		PrivExec:      fakePriv{trashDir: trashDir},
		TrashFunc: func(absPath string) (string, error) {
			return moveToTrashNoClobber(absPath, trashDir)
		},
		IsRunningFunc: func(bid, _ string) bool { return running[bid] },
		GracefulQuit: func(bid, _ string, _ time.Duration) (bool, error) {
			gracefulCalled = true
			running[bid] = false
			return true, nil
		},
		LastUsedFunc: func(string) time.Time { return time.Now().AddDate(0, -2, 0) },
		NeedsAdminFn: func(p string) bool { return p == app2Path },
		Now:          time.Now,
	}

	// 1. AC-UNINSTALL-03: Safari must be excluded from ListApps
	apps, err := eng.ListApps()
	if err != nil {
		t.Fatalf("ListApps: %v", err)
	}
	if len(apps) != 2 {
		t.Fatalf("expected 2 third-party apps (Safari shielded), got %d: %+v", len(apps), apps)
	}

	// Find TestTool & AdminApp
	var testTool, adminApp AppInfo
	for _, a := range apps {
		if a.BundleID == "com.demo.testtool" {
			testTool = a
		}
		if a.BundleID == "com.demo.adminapp" {
			adminApp = a
		}
	}

	// 2. AC-UNINSTALL-01 & AC-UNINSTALL-02: quit running app, keep unchecked pref, trash app + cache + sys leftover
	leftovers := eng.ScanLeftovers(testTool)
	if len(leftovers) != 3 {
		t.Fatalf("expected 3 leftovers for TestTool, got %d: %+v", len(leftovers), leftovers)
	}
	for i := range leftovers {
		if leftovers[i].Path == pref1 {
			leftovers[i].Selected = false // user chooses to keep preferences
		}
	}
	sum1 := eng.Uninstall(testTool, leftovers, nil)
	if sum1.Aborted || !gracefulCalled {
		t.Fatalf("expected graceful quit & successful uninstall, got sum=%+v graceful=%v", sum1, gracefulCalled)
	}
	if _, err := os.Stat(app1Path); !os.IsNotExist(err) {
		t.Fatalf("expected TestTool.app moved to Trash")
	}
	if _, err := os.Stat(filepath.Join(trashDir, "TestTool.app")); err != nil {
		t.Fatalf("expected TestTool.app inside Trash: %v", err)
	}
	if _, err := os.Stat(pref1); err != nil {
		t.Fatalf("unchecked preference file should be preserved: %v", err)
	}
	if _, err := os.Stat(cache1); !os.IsNotExist(err) {
		t.Fatalf("expected cache1 trashed")
	}
	if _, err := os.Stat(sysSup1); !os.IsNotExist(err) {
		t.Fatalf("expected sysSup1 trashed via PrivExec")
	}

	// 3. AC-UNINSTALL-03: AdminApp requires admin; when admin prompt is cancelled, ZERO user leftovers may be removed!
	eng.PrivExec = fakePriv{err: macos.ErrAuthCancelled}
	leftovers2 := eng.ScanLeftovers(adminApp)
	sum2 := eng.Uninstall(adminApp, leftovers2, nil)
	if !sum2.Aborted || sum2.AbortReason != core.ReasonAdminCancelled {
		t.Fatalf("expected uninstall aborted on cancelled admin auth, got %+v", sum2)
	}
	if _, err := os.Stat(app2Path); err != nil {
		t.Fatalf("AdminApp.app must remain intact")
	}
	if _, err := os.Stat(pref2); err != nil {
		t.Fatalf("AdminApp user pref must remain intact (no half-uninstall!): %v", err)
	}
}
