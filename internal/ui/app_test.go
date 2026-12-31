package ui

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"

	"macos-diskclean/internal/analyzer"
	"macos-diskclean/internal/cleaner"
	"macos-diskclean/internal/core"
	"macos-diskclean/internal/rules"
	"macos-diskclean/internal/safety"
	"macos-diskclean/internal/uninstaller"
)

func buildTestAppModel(t *testing.T) *AppModel {
	t.Helper()
	home := t.TempDir()
	cacheFile := filepath.Join(home, "Library", "Caches", "Google", "Chrome", "Default", "cache.bin")
	_ = os.MkdirAll(filepath.Dir(cacheFile), 0o755)
	_ = os.WriteFile(cacheFile, make([]byte, 16384), 0o644)

	ws, err := safety.NewWhitelistStore(home, filepath.Join(home, "wl.json"))
	if err != nil {
		t.Fatalf("NewWhitelistStore: %v", err)
	}
	guard := safety.NewGuard(home, ws, nil)
	cleanEng := &cleaner.Engine{
		HomeDir: home,
		AppDirs: []string{filepath.Join(home, "Applications")},
		Guard:   guard,
		Rules: []rules.CleanRule{
			{
				ID:       "browser-chrome",
				Category: "浏览器缓存",
				Name:     "Chrome 缓存",
				Paths:    []string{"~/Library/Caches/Google/Chrome/*"},
				Safety:   core.SafetySafe,
			},
		},
		Now: time.Now,
	}
	analyzeEng, err := analyzer.NewEngine(home, guard)
	if err != nil {
		t.Fatalf("analyzer.NewEngine: %v", err)
	}
	uninstEng := uninstaller.NewEngine(home, guard, nil)
	uninstEng.AppDirs = []string{filepath.Join(home, "Applications")}

	return NewAppModelWithEngines(home, guard, ws, cleanEng, analyzeEng, uninstEng)
}

func TestAppUINavigationAndCleanFlow(t *testing.T) {
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	model := buildTestAppModel(t)
	tt := myui.NewTester(model.RootView(), 1040, 680)

	// 1. Initial Clean idle screen renders properly
	if !tt.HasText("扫描可清理的缓存与垃圾") {
		t.Fatalf("expected Clean idle screen text, got texts: %v", tt.Texts())
	}

	// 2. Trigger scan and wait for async Post to land
	if err := tt.Click("开始扫描"); err != nil {
		t.Fatalf("click 开始扫描: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("浏览器缓存") {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !tt.HasText("浏览器缓存") {
		t.Fatalf("expected scan results with 浏览器缓存, got texts: %v", tt.Texts())
	}

	// 3. Switch across all 4 tabs and verify each mounts cleanly without panic
	for _, tab := range []struct {
		clickLabel string
		wantText   string
	}{
		{"磁盘空间分析", "当前目录合计"},
		{"应用彻底卸载", "已自动隐藏 macOS 系统自带应用"},
		{"白名单与权限", "内置安全保护清单（只读，不可关闭）"},
	} {
		if err := tt.Click(tab.clickLabel); err != nil {
			t.Fatalf("click tab %s: %v", tab.clickLabel, err)
		}
		tt.Frame()
		if !tt.HasText(tab.wantText) {
			t.Fatalf("tab %s missing expected text %q; got: %v", tab.clickLabel, tab.wantText, tt.Texts())
		}
	}

	// 4. Verify zero untracked signal reads and zero render-phase signal write warnings
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads detected: %v", u)
	}
	if strings.Contains(logBuf.String(), "writes a signal") {
		t.Errorf("unexpected mygo signal write warning during render:\n%s", logBuf.String())
	}
}

func TestThemeSwitchingAndPersistence(t *testing.T) {
	model := buildTestAppModel(t)
	var applied []core.ThemeMode
	model.ApplyThemeFn = func(m core.ThemeMode) { applied = append(applied, m) }

	tt := myui.NewTester(model.RootView(), 1040, 680)
	if err := tt.Click("深色"); err != nil {
		t.Fatalf("click 深色: %v", err)
	}
	tt.Frame()
	if model.ThemeMode.Peek() != core.ThemeDark {
		t.Fatalf("expected ThemeDark, got %s", model.ThemeMode.Peek())
	}
	if got := core.LoadPreferences(model.PrefsPath).Theme; got != core.ThemeDark {
		t.Fatalf("expected persisted ThemeDark, got %s", got)
	}

	if err := tt.Click("浅色"); err != nil {
		t.Fatalf("click 浅色: %v", err)
	}
	tt.Frame()
	if model.ThemeMode.Peek() != core.ThemeLight {
		t.Fatalf("expected ThemeLight, got %s", model.ThemeMode.Peek())
	}
	if len(applied) != 2 || applied[0] != core.ThemeDark || applied[1] != core.ThemeLight {
		t.Fatalf("unexpected ApplyThemeFn calls: %+v", applied)
	}
}
