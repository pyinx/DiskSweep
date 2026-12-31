package uninstaller

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"howett.net/plist"

	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	"macos-diskclean/internal/safety"
)

// LeftoverItem represents one related user-level or system-level leftover file/dir of an app.
type LeftoverItem struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"` // e.g. "应用支持", "缓存", "偏好设置", "后台启动项", "系统守护进程"
	Path       string `json:"path"`
	Bytes      int64  `json:"bytes"`
	IsSystem   bool   `json:"is_system"`
	IsLaunchd  bool   `json:"is_launchd"`
	Selected   bool   `json:"selected"`
}

// AppInfo represents an installed third-party macOS application.
type AppInfo struct {
	Name          string         `json:"name"`
	BundleID      string         `json:"bundle_id"`
	Path          string         `json:"path"`
	IconFile      string         `json:"icon_file,omitempty"`
	AppBytes      int64          `json:"app_bytes"`
	LastUsed      time.Time      `json:"last_used"`
	Running       bool           `json:"running"`
	NeedsAdminApp bool           `json:"needs_admin_app"` // Whether removing the .app itself requires admin
	Leftovers     []LeftoverItem `json:"leftovers,omitempty"`
}

// QuitDecision is returned by UI callback when graceful 5s quit times out.
type QuitDecision int

const (
	QuitSkip  QuitDecision = iota
	QuitForce              // Send SIGKILL
)

// UninstallSummary summarizes the outcome of uninstalling one application.
type UninstallSummary struct {
	AppName      string            `json:"app_name"`
	Aborted      bool              `json:"aborted"`
	AbortReason  core.SkipOrFailReason `json:"abort_reason,omitempty"`
	TrashedBytes int64             `json:"trashed_bytes"`
	Trashed      []core.ItemResult `json:"trashed"`
	Skipped      []core.ItemResult `json:"skipped"`
	Failed       []core.ItemResult `json:"failed"`
}

// Engine scans installed apps, discovers leftovers per PRD Appendix C, and safely moves them to Trash.
type Engine struct {
	HomeDir       string
	AppDirs       []string
	SystemLibRoot string // Defaults to "/Library" (overrideable in tests)
	ReceiptsRoot  string // Defaults to "/private/var/db/receipts"
	Guard         *safety.Guard
	PrivExec      macos.PrivExecutor
	TrashFunc     func(absPath string) (string, error)
	IsRunningFunc func(bundleID, appPath string) bool
	GracefulQuit  func(bundleID, appPath string, timeout time.Duration) (bool, error)
	ForceQuit     func(bundleID, appPath string) error
	BootoutFunc   func(plistPath string, isSystem bool)
	LastUsedFunc  func(appPath string) time.Time
	NeedsAdminFn  func(appPath string) bool
	Now           func() time.Time
}

// NewEngine creates an uninstaller engine with macOS defaults.
func NewEngine(homeDir string, guard *safety.Guard, priv macos.PrivExecutor) *Engine {
	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}
	return &Engine{
		HomeDir:       filepath.Clean(homeDir),
		AppDirs:       []string{"/Applications", filepath.Join(homeDir, "Applications")},
		SystemLibRoot: "/Library",
		ReceiptsRoot:  "/private/var/db/receipts",
		Guard:         guard,
		PrivExec:      priv,
		TrashFunc:     macos.MoveToTrash,
		IsRunningFunc: macos.IsAppRunning,
		GracefulQuit:  macos.QuitAppGracefully,
		ForceQuit:     macos.ForceQuitApp,
		BootoutFunc:   macos.BootoutLaunchPlist,
		LastUsedFunc:  macos.QueryLastUsedTime,
		NeedsAdminFn:  pathNeedsAdminToMove,
		Now:           time.Now,
	}
}

// ListApps scans /Applications and ~/Applications concurrently, shielding macOS built-in system apps (AC-UNINSTALL-03).
func (e *Engine) ListApps() ([]AppInfo, error) {
	var paths []string
	seen := make(map[string]bool)

	for _, root := range e.AppDirs {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !strings.HasSuffix(ent.Name(), ".app") {
				continue
			}
			appPath := filepath.Join(root, ent.Name())
			if seen[appPath] {
				continue
			}
			seen[appPath] = true
			paths = append(paths, appPath)
		}
	}

	// Capture running bundle IDs once instead of spawning pgrep per app.
	var runningBundles map[string]bool
	if e.Guard != nil && e.Guard.Processes != nil {
		runningBundles = e.Guard.Processes.RunningBundleIDs()
	}

	var (
		mu   sync.Mutex
		apps []AppInfo
		wg   sync.WaitGroup
		sem  = make(chan struct{}, 16)
	)
	for _, p := range paths {
		appPath := p
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			info, keep := e.inspectApp(appPath, runningBundles)
			if !keep {
				return
			}
			mu.Lock()
			apps = append(apps, info)
			mu.Unlock()
		}()
	}
	wg.Wait()

	sort.Slice(apps, func(i, j int) bool {
		if apps[i].AppBytes != apps[j].AppBytes {
			return apps[i].AppBytes > apps[j].AppBytes
		}
		return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name)
	})
	return apps, nil
}

func (e *Engine) inspectApp(appPath string, runningBundles map[string]bool) (AppInfo, bool) {
	fallbackName := strings.TrimSuffix(filepath.Base(appPath), ".app")
	info := AppInfo{
		Name: fallbackName,
		Path: appPath,
	}

	raw, err := os.ReadFile(filepath.Join(appPath, "Contents", "Info.plist"))
	if err == nil {
		var dict map[string]any
		if _, perr := plist.Unmarshal(raw, &dict); perr == nil {
			if v, ok := dict["CFBundleIdentifier"].(string); ok {
				info.BundleID = strings.TrimSpace(v)
			}
			if v, ok := dict["CFBundleDisplayName"].(string); ok && strings.TrimSpace(v) != "" {
				info.Name = strings.TrimSpace(v)
			} else if v, ok := dict["CFBundleName"].(string); ok && strings.TrimSpace(v) != "" {
				info.Name = strings.TrimSpace(v)
			}
			if v, ok := dict["CFBundleIconFile"].(string); ok {
				info.IconFile = strings.TrimSpace(v)
			}
		}
	}

	// Filter system / protected apps BEFORE measuring bundle size or spawning mdls.
	if e.Guard != nil && (e.Guard.IsSystemApp(info.Path, info.BundleID) || e.Guard.IsProtectedBundle(info.BundleID)) {
		return info, false
	}

	info.AppBytes = dirPhysicalSizeBudget(appPath, 1200*time.Millisecond)

	if e.LastUsedFunc != nil {
		info.LastUsed = e.LastUsedFunc(appPath)
	}
	if runningBundles != nil && info.BundleID != "" {
		info.Running = runningBundles[strings.ToLower(info.BundleID)]
	} else if e.IsRunningFunc != nil {
		info.Running = e.IsRunningFunc(info.BundleID, appPath)
	}
	if e.NeedsAdminFn != nil {
		info.NeedsAdminApp = e.NeedsAdminFn(appPath)
	}
	return info, true
}

// ScanLeftovers discovers all user-level and system-level related leftovers per PRD Appendix C.
func (e *Engine) ScanLeftovers(app AppInfo) []LeftoverItem {
	var list []LeftoverItem
	seen := make(map[string]bool)

	addIfExists := func(kind, p string, isSys, isLaunchd bool) {
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if seen[clean] {
			return
		}
		if _, err := os.Lstat(clean); err != nil {
			return
		}
		if e.Guard != nil {
			if _, verr := e.Guard.Validate(clean, safety.ModeUninstallTrash); verr != nil {
				return
			}
		}
		seen[clean] = true
		list = append(list, LeftoverItem{
			ID:        clean,
			Kind:      kind,
			Path:      clean,
			Bytes:     dirPhysicalSize(clean),
			IsSystem:  isSys,
			IsLaunchd: isLaunchd,
			Selected:  true,
		})
	}

	addGlob := func(kind, pattern string, isSys, isLaunchd bool) {
		matches, _ := filepath.Glob(pattern)
		for _, m := range matches {
			addIfExists(kind, m, isSys, isLaunchd)
		}
	}

	userLib := filepath.Join(e.HomeDir, "Library")
	bid := strings.TrimSpace(app.BundleID)
	appName := strings.TrimSuffix(filepath.Base(app.Path), ".app")
	displayName := strings.TrimSpace(app.Name)

	names := uniqueNonEmpty(appName, displayName)

	// ===== User-level leftovers (PRD Appendix C) =====
	for _, nm := range names {
		addIfExists("应用支持", filepath.Join(userLib, "Application Support", nm), false, false)
		addIfExists("缓存", filepath.Join(userLib, "Caches", nm), false, false)
		addIfExists("日志", filepath.Join(userLib, "Logs", nm), false, false)
		addIfExists("服务插件", filepath.Join(userLib, "Services", nm+".workflow"), false, false)
		addIfExists("快速查看插件", filepath.Join(userLib, "QuickLook", nm+".qlgenerator"), false, false)
		addIfExists("偏好设置面板", filepath.Join(userLib, "PreferencePanes", nm+".prefPane"), false, false)
		addIfExists("屏保组件", filepath.Join(userLib, "Screen Savers", nm+".saver"), false, false)
		addIfExists("框架组件", filepath.Join(userLib, "Frameworks", nm+".framework"), false, false)
		addIfExists("右键菜单扩展", filepath.Join(userLib, "Contextual Menu Items", nm+".plugin"), false, false)
	}
	if bid != "" {
		addIfExists("应用支持", filepath.Join(userLib, "Application Support", bid), false, false)
		addIfExists("缓存", filepath.Join(userLib, "Caches", bid), false, false)
		addIfExists("偏好设置", filepath.Join(userLib, "Preferences", bid+".plist"), false, false)
		addGlob("主机偏好设置", filepath.Join(userLib, "Preferences", "ByHost", bid+"*.plist"), false, false)
		addIfExists("日志", filepath.Join(userLib, "Logs", bid), false, false)
		addIfExists("窗口状态", filepath.Join(userLib, "Saved Application State", bid+".savedState"), false, false)
		addIfExists("沙盒容器", filepath.Join(userLib, "Containers", bid), false, false)
		addGlob("共享容器", filepath.Join(userLib, "Group Containers", "*"+bid+"*"), false, false)
		addIfExists("网页数据", filepath.Join(userLib, "WebKit", bid), false, false)
		addIfExists("网页内容数据", filepath.Join(userLib, "WebKit", "com.apple.WebKit.WebContent", bid), false, false)
		addIfExists("HTTP 存储", filepath.Join(userLib, "HTTPStorages", bid), false, false)
		addIfExists("Cookie", filepath.Join(userLib, "Cookies", bid+".binarycookies"), false, false)
		addIfExists("后台启动项", filepath.Join(userLib, "LaunchAgents", bid+".plist"), false, true)
		addIfExists("应用脚本", filepath.Join(userLib, "Application Scripts", bid), false, false)
		addIfExists("自动保存信息", filepath.Join(userLib, "Autosave Information", bid), false, false)
		addGlob("互联网插件", filepath.Join(userLib, "Internet Plug-Ins", bid+"*"), false, false)
		addGlob("CoreData 数据", filepath.Join(userLib, "CoreData", "*"+bid+"*"), false, false)
		addGlob("安装回执", filepath.Join(userLib, "Receipts", "*"+bid+"*"), false, false)
	}

	// ===== System-level leftovers (PRD Appendix C, requires admin) =====
	sysLib := e.SystemLibRoot
	for _, nm := range names {
		addIfExists("系统应用支持", filepath.Join(sysLib, "Application Support", nm), true, false)
		addIfExists("系统日志", filepath.Join(sysLib, "Logs", nm), true, false)
		addIfExists("系统框架", filepath.Join(sysLib, "Frameworks", nm+".framework"), true, false)
		addIfExists("系统快速查看插件", filepath.Join(sysLib, "QuickLook", nm+".qlgenerator"), true, false)
		addIfExists("系统聚焦插件", filepath.Join(sysLib, "Spotlight", nm+".mdimporter"), true, false)
		addIfExists("系统偏好面板", filepath.Join(sysLib, "PreferencePanes", nm+".prefPane"), true, false)
		addIfExists("系统右键菜单", filepath.Join(sysLib, "Contextual Menu Items", nm+".plugin"), true, false)
	}
	if bid != "" {
		addIfExists("系统应用支持", filepath.Join(sysLib, "Application Support", bid), true, false)
		addIfExists("系统启动代理", filepath.Join(sysLib, "LaunchAgents", bid+".plist"), true, true)
		addIfExists("系统守护进程", filepath.Join(sysLib, "LaunchDaemons", bid+".plist"), true, true)
		addGlob("特权辅助组件", filepath.Join(sysLib, "PrivilegedHelperTools", bid+"*"), true, false)
		addIfExists("系统偏好设置", filepath.Join(sysLib, "Preferences", bid+".plist"), true, false)
		addIfExists("系统日志", filepath.Join(sysLib, "Logs", bid), true, false)
		addGlob("系统安装回执", filepath.Join(e.ReceiptsRoot, "*"+bid+"*"), true, false)
		addGlob("系统安装回执", filepath.Join(sysLib, "Receipts", "*"+bid+"*"), true, false)
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].IsSystem != list[j].IsSystem {
			return !list[i].IsSystem
		}
		return list[i].Bytes > list[j].Bytes
	})
	return list
}

// Uninstall safely quits the running app (5s graceful timeout), handles admin authorization atomically
// to prevent half-uninstalled state (AC-UNINSTALL-03), and moves app + selected leftovers to Trash.
func (e *Engine) Uninstall(app AppInfo, leftovers []LeftoverItem, onQuitTimeout func(appName string) QuitDecision) *UninstallSummary {
	sum := &UninstallSummary{AppName: app.Name}

	// Double-check system app protection
	if e.Guard != nil && (e.Guard.IsSystemApp(app.Path, app.BundleID) || e.Guard.IsProtectedBundle(app.BundleID)) {
		sum.Aborted = true
		sum.AbortReason = core.ReasonProtected
		return sum
	}

	// 1. If running, attempt graceful 5s quit first (AC-UNINSTALL-02).
	if e.IsRunningFunc != nil && e.IsRunningFunc(app.BundleID, app.Path) {
		exited := false
		if e.GracefulQuit != nil {
			exited, _ = e.GracefulQuit(app.BundleID, app.Path, 5*time.Second)
		}
		if !exited {
			decision := QuitSkip
			if onQuitTimeout != nil {
				decision = onQuitTimeout(app.Name)
			}
			if decision != QuitForce {
				sum.Aborted = true
				sum.AbortReason = core.ReasonRunning
				return sum
			}
			if e.ForceQuit != nil {
				if err := e.ForceQuit(app.BundleID, app.Path); err != nil {
					sum.Aborted = true
					sum.AbortReason = core.ReasonRunning
					return sum
				}
			}
		}
	}

	// Partition selected items into user-level vs privileged system-level.
	var privTasks []macos.PrivTask
	var userLeftovers []LeftoverItem

	appNeedsAdmin := app.NeedsAdminApp
	if e.NeedsAdminFn != nil {
		appNeedsAdmin = appNeedsAdmin || e.NeedsAdminFn(app.Path)
	}
	if appNeedsAdmin {
		privTasks = append(privTasks, macos.PrivTask{
			ID:     "app:" + app.Path,
			Name:   app.Name + " (应用本体)",
			Path:   app.Path,
			Bytes:  app.AppBytes,
			Action: macos.PrivActionTrash,
		})
	}

	for _, lf := range leftovers {
		if !lf.Selected {
			continue
		}
		if lf.IsSystem {
			act := macos.PrivActionTrash
			if lf.IsLaunchd {
				act = macos.PrivActionBootoutTrash
			}
			privTasks = append(privTasks, macos.PrivTask{
				ID:     "sys:" + lf.Path,
				Name:   lf.Kind + " · " + filepath.Base(lf.Path),
				Path:   lf.Path,
				Bytes:  lf.Bytes,
				Action: act,
			})
		} else {
			userLeftovers = append(userLeftovers, lf)
		}
	}

	// 2. CRITICAL INVARIANT (AC-UNINSTALL-03):
	// Execute privileged tasks FIRST when the .app bundle itself needs admin.
	// If admin authorization is cancelled/denied, abort BEFORE touching any user leftovers!
	if len(privTasks) > 0 {
		if e.PrivExec == nil {
			if appNeedsAdmin {
				sum.Aborted = true
				sum.AbortReason = core.ReasonUninstallAborted
				return sum
			}
			for _, pt := range privTasks {
				sum.Failed = append(sum.Failed, core.ItemResult{
					ID:         pt.ID,
					Name:       pt.Name,
					Path:       pt.Path,
					Bytes:      pt.Bytes,
					Status:     core.StatusFailed,
					Reason:     core.ReasonAdminRequired,
					FinishedAt: e.Now(),
				})
			}
		} else {
			results, err := e.PrivExec.Execute(macos.PrivManifest{
				HomeDir: e.HomeDir,
				Tasks:   privTasks,
			})
			if err != nil {
				if appNeedsAdmin {
					sum.Aborted = true
					if errors.Is(err, macos.ErrAuthCancelled) {
						sum.AbortReason = core.ReasonAdminCancelled
					} else {
						sum.AbortReason = core.ReasonUninstallAborted
					}
					return sum
				}
				reason := core.ReasonCommandFailed
				if errors.Is(err, macos.ErrAuthCancelled) {
					reason = core.ReasonAdminCancelled
				}
				for _, pt := range privTasks {
					sum.Failed = append(sum.Failed, core.ItemResult{
						ID:         pt.ID,
						Name:       pt.Name,
						Path:       pt.Path,
						Bytes:      pt.Bytes,
						Status:     core.StatusFailed,
						Reason:     reason,
						Detail:     err.Error(),
						FinishedAt: e.Now(),
					})
				}
			} else {
				appMovedOK := !appNeedsAdmin
				for _, r := range results {
					if r.ID == "app:"+app.Path && r.Status == core.StatusTrashed {
						appMovedOK = true
					}
					switch r.Status {
					case core.StatusTrashed:
						sum.Trashed = append(sum.Trashed, r)
						sum.TrashedBytes += r.Bytes
					case core.StatusSkipped:
						sum.Skipped = append(sum.Skipped, r)
					default:
						sum.Failed = append(sum.Failed, r)
					}
				}
				if !appMovedOK {
					sum.Aborted = true
					sum.AbortReason = core.ReasonUninstallAborted
					return sum
				}
			}
		}
	}

	// 3. Move user-writable .app bundle to Trash if it did not require admin.
	if !appNeedsAdmin {
		res := e.trashUserPath("app:"+app.Path, app.Name+" (应用本体)", app.Path, app.AppBytes, false)
		if res.Status != core.StatusTrashed {
			sum.Failed = append(sum.Failed, res)
			sum.Aborted = true
			sum.AbortReason = res.Reason
			return sum
		}
		sum.Trashed = append(sum.Trashed, res)
		sum.TrashedBytes += res.Bytes
	}

	// 4. Move selected user-level leftovers to Trash.
	for _, lf := range userLeftovers {
		res := e.trashUserPath("user:"+lf.Path, lf.Kind+" · "+filepath.Base(lf.Path), lf.Path, lf.Bytes, lf.IsLaunchd)
		switch res.Status {
		case core.StatusTrashed:
			sum.Trashed = append(sum.Trashed, res)
			sum.TrashedBytes += res.Bytes
		case core.StatusSkipped:
			sum.Skipped = append(sum.Skipped, res)
		default:
			sum.Failed = append(sum.Failed, res)
		}
	}

	allRes := make([]core.ItemResult, 0, len(sum.Trashed)+len(sum.Skipped)+len(sum.Failed))
	allRes = append(allRes, sum.Trashed...)
	allRes = append(allRes, sum.Skipped...)
	allRes = append(allRes, sum.Failed...)
	_ = core.WriteAuditLog(e.HomeDir, core.AuditRecord{
		Timestamp:  e.Now(),
		Module:     "uninstall",
		TotalTrash: sum.TrashedBytes,
		Results:    allRes,
	})
	return sum
}

func (e *Engine) trashUserPath(id, name, absPath string, bytes int64, isLaunchd bool) core.ItemResult {
	res := core.ItemResult{
		ID:         id,
		Name:       name,
		Path:       absPath,
		Bytes:      bytes,
		FinishedAt: e.Now(),
	}
	if e.Guard != nil {
		if reason, err := e.Guard.Validate(absPath, safety.ModeUninstallTrash); err != nil {
			res.Status = core.StatusSkipped
			res.Reason = reason
			res.Detail = err.Error()
			return res
		}
	}
	if _, err := os.Lstat(absPath); errors.Is(err, os.ErrNotExist) {
		res.Status = core.StatusSkipped
		res.Reason = core.ReasonMissing
		return res
	}
	if isLaunchd && e.BootoutFunc != nil {
		e.BootoutFunc(absPath, false)
	}
	dest, err := e.TrashFunc(absPath)
	if err != nil {
		res.Status = core.StatusFailed
		res.Reason = core.ReasonPermission
		res.Detail = err.Error()
		return res
	}
	res.Status = core.StatusTrashed
	res.TrashPath = dest
	return res
}

func pathNeedsAdminToMove(appPath string) bool {
	info, err := os.Lstat(appPath)
	if err == nil {
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Uid == 0 && os.Getuid() != 0 {
			return true
		}
	}
	parent := filepath.Dir(appPath)
	if pInfo, err := os.Stat(parent); err == nil {
		if st, ok := pInfo.Sys().(*syscall.Stat_t); ok {
			// If parent directory is owned by root and not writable by current user
			if st.Uid == 0 && os.Getuid() != 0 && pInfo.Mode().Perm()&0o002 == 0 {
				// Probe actual writability cleanly via syscall.Access W_OK
				if syscall.Access(parent, 0x2) != nil {
					return true
				}
			}
		}
	}
	return false
}

func dirPhysicalSize(root string) int64 {
	return dirPhysicalSizeBudget(root, 2*time.Second)
}

func dirPhysicalSizeBudget(root string, budget time.Duration) int64 {
	info, err := os.Lstat(root)
	if err != nil {
		return 0
	}
	if !info.IsDir() {
		return macos.PhysicalSize(info, nil)
	}
	seen := make(map[macos.FileKey]struct{})
	var total int64
	var count int
	var deadline time.Time
	if budget > 0 {
		deadline = time.Now().Add(budget)
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
		if !deadline.IsZero() && count&511 == 0 && time.Now().After(deadline) {
			return fs.SkipAll
		}
		if werr != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			total += macos.PhysicalSize(fi, seen)
			count++
		}
		return nil
	})
	return total
}

func uniqueNonEmpty(vals ...string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, v := range vals {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
