package cleaner

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"howett.net/plist"

	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	"macos-diskclean/internal/rules"
	"macos-diskclean/internal/safety"
)

const OrphanAgeDays = 60

// CleanItem is one concrete scannable target presented in the Clean review view.
type CleanItem struct {
	ID          string           `json:"id"`
	RuleID      string           `json:"rule_id"`
	Category    string           `json:"category"`
	Name        string           `json:"name"`
	Path        string           `json:"path"`
	DisplayPath string           `json:"display_path"`
	Bytes       int64            `json:"bytes"`
	Partial     bool             `json:"partial,omitempty"` // True when per-dir time budget hit (Bytes is a lower bound)
	FileCount   int              `json:"file_count"`
	Safety      core.SafetyLevel `json:"safety"`
	NeedsAdmin  bool             `json:"needs_admin"`
	NeedsFDA    bool             `json:"needs_fda"`
	OwnerProcs  []string         `json:"owner_procs,omitempty"`
	RunningApp  string           `json:"running_app,omitempty"`
	Description string           `json:"description,omitempty"`
	ManualHint  string           `json:"manual_hint,omitempty"`
	Command     []string         `json:"command,omitempty"`
	TimeoutSec  int              `json:"timeout_sec,omitempty"`
	MinAgeDays  int              `json:"min_age_days,omitempty"`
	FileExts    []string         `json:"file_exts,omitempty"`
	SnapshotTS  string           `json:"snapshot_ts,omitempty"` // Non-empty for Time Machine local snapshots
	Selected    bool             `json:"selected"`
}

// CategoryGroup groups CleanItems by category for collapsible UI cards.
type CategoryGroup struct {
	Name       string           `json:"name"`
	Safety     core.SafetyLevel `json:"safety"`
	TotalBytes int64            `json:"total_bytes"`
	Items      []CleanItem      `json:"items"`
}

// ScanResult holds the full scan output.
type ScanResult struct {
	Groups       []CategoryGroup `json:"groups"`
	TotalBytes   int64           `json:"total_bytes"`
	TotalItems   int             `json:"total_items"`
	SkippedFDA   bool            `json:"skipped_fda"`
	ScannedAt    time.Time       `json:"scanned_at"`
}

// CleanSummary reports the final execution outcome.
type CleanSummary struct {
	FreedBytes int64             `json:"freed_bytes"`
	Cancelled  bool              `json:"cancelled"`
	Cleaned    []core.ItemResult `json:"cleaned"`
	Skipped    []core.ItemResult `json:"skipped"`
	Failed     []core.ItemResult `json:"failed"`
}

// ProgressCallback reports live progress during scan or execution.
type ProgressCallback func(phase string, current string, bytesSoFar int64, done, total int)

// Engine coordinates scanning and safe direct-delete cleanup.
type Engine struct {
	HomeDir          string
	AppDirs          []string // Defaults to ["/Applications", "~/Applications"]
	ProjectRoots     []string // Nil = auto-detect common dev workspaces under HomeDir; empty slice disables
	StaleProjectDays int      // Defaults to DefaultStaleProjectDays (14)
	MinArtifactBytes int64    // Defaults to DefaultMinArtifactBytes (10 MB)
	Guard            *safety.Guard
	Rules            []rules.CleanRule
	PrivExec         macos.PrivExecutor
	ListSnapshots    func(ctx context.Context) ([]macos.LocalSnapshot, error)
	DiskUsageFn      func() (core.DiskUsage, error)
	RunCmd           func(ctx context.Context, timeout time.Duration, args []string) (string, error)
	Now              func() time.Time
}

// NewEngine creates a cleaner engine with embedded Mole-derived rules.
func NewEngine(homeDir string, guard *safety.Guard, priv macos.PrivExecutor) (*Engine, error) {
	if homeDir == "" {
		var err error
		homeDir, err = os.UserHomeDir()
		if err != nil {
			return nil, err
		}
	}
	loaded, err := rules.LoadCleanRules()
	if err != nil {
		return nil, err
	}
	return &Engine{
		HomeDir:  filepath.Clean(homeDir),
		AppDirs:  []string{"/Applications", filepath.Join(homeDir, "Applications")},
		Guard:    guard,
		Rules:    loaded,
		PrivExec: priv,
		RunCmd:   macos.RunCommandWithTimeout,
		Now:      time.Now,
	}, nil
}

const perDirMeasureBudget = 2 * time.Second

// Scan evaluates all enabled rules with path-level deduplication and a 16-worker pool,
// plus 60-day inactive orphan app leftover detection.
func (e *Engine) Scan(ctx context.Context, progress ProgressCallback) (*ScanResult, error) {
	// Order specific rules before catch-all ~/Library/Caches/* and ~/Library/Logs/* so
	// every filesystem path is claimed once and never walked twice.
	ordered := make([]rules.CleanRule, 0, len(e.Rules))
	var catchAll []rules.CleanRule
	for _, r := range e.Rules {
		if r.ID == "user-caches" || r.ID == "user-logs" {
			catchAll = append(catchAll, r)
		} else {
			ordered = append(ordered, r)
		}
	}
	ordered = append(ordered, catchAll...)

	type scanJob struct {
		rule     rules.CleanRule
		path     string
		filtered bool
	}

	claimed := make(map[string]bool)
	var jobs []scanJob
	var skippedFDA bool

	// Phase 1: fast path expansion & deduplication (no heavy WalkDir yet)
	for _, r := range ordered {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if r.MinAgeDays > 0 || len(r.FileExts) > 0 {
			for _, raw := range r.Paths {
				expanded := e.expandPath(raw)
				matches := []string{expanded}
				if strings.Contains(expanded, "*") {
					matches, _ = filepath.Glob(expanded)
				}
				for _, m := range matches {
					clean := filepath.Clean(m)
					if claimed[clean] {
						continue
					}
					claimed[clean] = true
					jobs = append(jobs, scanJob{rule: r, path: clean, filtered: true})
				}
			}
			continue
		}
		if r.FindDirName != "" {
			found := e.findNamedDirs(ctx, r.FindRoots, r.FindDirName, r.FindMaxDepth)
			for _, p := range found {
				clean := filepath.Clean(p)
				if claimed[clean] {
					continue
				}
				claimed[clean] = true
				jobs = append(jobs, scanJob{rule: r, path: clean})
			}
			continue
		}
		for _, raw := range r.Paths {
			expanded := e.expandPath(raw)
			var matches []string
			if strings.ContainsAny(expanded, "*?[") {
				matches, _ = filepath.Glob(expanded)
				parent := filepath.Dir(strings.Split(expanded, "*")[0])
				if _, err := os.ReadDir(parent); errors.Is(err, os.ErrPermission) {
					skippedFDA = true
				}
			} else {
				if _, err := os.Lstat(expanded); err == nil {
					matches = []string{expanded}
				} else if errors.Is(err, os.ErrPermission) {
					skippedFDA = true
				}
			}
			for _, m := range matches {
				clean := filepath.Clean(m)
				if claimed[clean] {
					continue
				}
				claimed[clean] = true
				jobs = append(jobs, scanJob{rule: r, path: clean})
			}
		}
	}

	// Phase 2: measure all claimed paths concurrently with 16 workers and per-dir time budget.
	var (
		mu         sync.Mutex
		allItems   []CleanItem
		totalSoFar int64
		doneSteps  int
	)
	totalSteps := len(jobs) + 1
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup

	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		job := j
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}

			var (
				it     CleanItem
				hitFDA bool
				ok     bool
			)
			if job.filtered {
				it, hitFDA, ok = e.buildFilteredItem(ctx, job.rule, job.path)
			} else {
				it, hitFDA, ok = e.buildPathItem(ctx, job.rule, job.path)
			}

			mu.Lock()
			if hitFDA {
				skippedFDA = true
			}
			if ok {
				allItems = append(allItems, it)
				if it.Safety != core.SafetyManual {
					totalSoFar += it.Bytes
				}
			}
			doneSteps++
			curDone, curBytes := doneSteps, totalSoFar
			mu.Unlock()

			if progress != nil && (curDone == len(jobs) || curDone%8 == 0) {
				progress("scan", job.rule.Category, curBytes, curDone, totalSteps)
			}
		}()
	}
	wg.Wait()

	// Phase 3: run orphan app detection, stale project artifact purge, Time Machine snapshots,
	// and macOS Purgeable insight concurrently.
	if ctx.Err() == nil {
		var (
			orphans        []CleanItem
			staleArtifacts []CleanItem
			tmSnaps        []CleanItem
			purgeableItems []CleanItem
			p3wg           sync.WaitGroup
		)
		p3wg.Add(4)
		go func() {
			defer p3wg.Done()
			orphans = e.scanOrphans(ctx)
		}()
		go func() {
			defer p3wg.Done()
			staleArtifacts = e.scanStaleProjectArtifacts(ctx)
		}()
		go func() {
			defer p3wg.Done()
			tmSnaps = e.scanTimeMachineSnapshots(ctx)
		}()
		go func() {
			defer p3wg.Done()
			purgeableItems = e.scanSystemDataPurgeable()
		}()
		p3wg.Wait()

		for _, batch := range [][]CleanItem{orphans, staleArtifacts, tmSnaps, purgeableItems} {
			for _, it := range batch {
				cleanP := filepath.Clean(it.Path)
				if it.SnapshotTS == "" && !strings.HasPrefix(it.Path, "system://") && claimed[cleanP] {
					continue
				}
				claimed[cleanP] = true
				allItems = append(allItems, it)
				if it.Safety != core.SafetyManual {
					totalSoFar += it.Bytes
				}
			}
		}
		if progress != nil {
			progress("scan", "孤儿残留、闲置构建与系统透视", totalSoFar, totalSteps, totalSteps)
		}
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	return e.groupItems(allItems, skippedFDA), nil
}

func (e *Engine) buildFilteredItem(ctx context.Context, r rules.CleanRule, dirPath string) (CleanItem, bool, bool) {
	if _, err := os.Stat(dirPath); err != nil {
		return CleanItem{}, errors.Is(err, os.ErrPermission), false
	}
	if e.Guard != nil && e.Guard.Whitelist != nil && e.Guard.Whitelist.Matches(dirPath) {
		return CleanItem{}, false, false
	}
	cutoff := e.Now().AddDate(0, 0, -r.MinAgeDays)
	extSet := make(map[string]bool, len(r.FileExts))
	for _, ext := range r.FileExts {
		extSet[strings.ToLower(ext)] = true
	}

	var total int64
	var count int
	var permErr bool
	var partial bool
	deadline := time.Now().Add(perDirMeasureBudget)
	_ = filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if count&511 == 0 && time.Now().After(deadline) {
			partial = true
			return fs.SkipAll
		}
		if err != nil {
			if errors.Is(err, os.ErrPermission) {
				permErr = true
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if len(extSet) > 0 && !extSet[strings.ToLower(filepath.Ext(p))] {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		if r.MinAgeDays > 0 && info.ModTime().After(cutoff) {
			return nil
		}
		total += macos.PhysicalSize(info, nil)
		count++
		return nil
	})
	if ctx.Err() != nil || total <= 0 || count == 0 {
		return CleanItem{}, permErr, false
	}
	running, _ := e.Guard.IsAnyOwnerRunning(r.OwnerProcs)
	return CleanItem{
		ID:          r.ID + ":" + dirPath,
		RuleID:      r.ID,
		Category:    r.Category,
		Name:        r.Name + " (" + filepath.Base(dirPath) + ")",
		Path:        dirPath,
		DisplayPath: e.displayPath(dirPath),
		Bytes:       total,
		Partial:     partial,
		FileCount:   count,
		Safety:      r.Safety,
		NeedsAdmin:  r.NeedsAdmin,
		NeedsFDA:    r.NeedsFDA,
		OwnerProcs:  r.OwnerProcs,
		RunningApp:  running,
		Description: r.Description,
		ManualHint:  r.ManualHint,
		MinAgeDays:  r.MinAgeDays,
		FileExts:    r.FileExts,
		Selected:    r.Safety == core.SafetySafe,
	}, permErr, true
}

func (e *Engine) buildPathItem(ctx context.Context, r rules.CleanRule, absPath string) (CleanItem, bool, bool) {
	if ctx.Err() != nil {
		return CleanItem{}, false, false
	}
	clean := filepath.Clean(absPath)

	// Rule-level exclude substrings
	for _, sub := range r.ExcludeSubstr {
		if strings.Contains(clean, sub) {
			return CleanItem{}, false, false
		}
	}

	// Enforce single authoritative safety guard (except manual hint items which are never deleted).
	if r.Safety != core.SafetyManual && e.Guard != nil {
		if _, err := e.Guard.Validate(clean, safety.ModeClean); err != nil {
			return CleanItem{}, false, false
		}
	}

	sz, count, permErr, partial := measurePathSize(ctx, clean, perDirMeasureBudget)
	if ctx.Err() != nil || sz <= 0 || (r.MinBytes > 0 && sz < r.MinBytes) {
		return CleanItem{}, permErr, false
	}

	running := ""
	if e.Guard != nil {
		running, _ = e.Guard.IsAnyOwnerRunning(r.OwnerProcs)
		// Also infer owner from bundle-id-like folder name in ~/Library/Caches/<bundleID>
		if running == "" {
			base := filepath.Base(clean)
			if strings.Contains(base, ".") {
				running, _ = e.Guard.IsAnyOwnerRunning([]string{base})
			}
		}
	}

	itemName := r.Name
	base := filepath.Base(clean)
	if base != "" && !strings.Contains(itemName, base) && r.Safety != core.SafetyManual {
		itemName = base + " · " + r.Name
	}

	return CleanItem{
		ID:          r.ID + ":" + clean,
		RuleID:      r.ID,
		Category:    r.Category,
		Name:        itemName,
		Path:        clean,
		DisplayPath: e.displayPath(clean),
		Bytes:       sz,
		Partial:     partial,
		FileCount:   count,
		Safety:      r.Safety,
		NeedsAdmin:  r.NeedsAdmin,
		NeedsFDA:    r.NeedsFDA,
		OwnerProcs:  r.OwnerProcs,
		RunningApp:  running,
		Description: r.Description,
		ManualHint:  r.ManualHint,
		Command:     r.Command,
		TimeoutSec:  r.TimeoutSec,
		Selected:    r.Safety == core.SafetySafe,
	}, permErr, true
}

func (e *Engine) findNamedDirs(ctx context.Context, roots []string, targetSuffix string, maxDepth int) []string {
	if maxDepth <= 0 {
		maxDepth = 4
	}
	targetSuffix = filepath.Clean(targetSuffix)
	parts := strings.Split(targetSuffix, string(filepath.Separator))
	leafName := parts[len(parts)-1]

	var results []string
	for _, rawRoot := range roots {
		root := e.expandPath(rawRoot)
		if _, err := os.Stat(root); err != nil {
			continue
		}
		rootDepth := strings.Count(filepath.Clean(root), string(filepath.Separator))
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil || !d.IsDir() {
				return nil
			}
			cleanP := filepath.Clean(p)
			name := d.Name()
			depth := strings.Count(cleanP, string(filepath.Separator)) - rootDepth
			// Skip heavy system/media/toolchain trees when walking ~ for project build caches.
			if root == e.HomeDir && depth == 1 {
				if strings.HasPrefix(name, ".") || name == "Library" || name == "Pictures" || name == "Movies" || name == "Music" || name == "Applications" || name == "go" || name == "anaconda3" || name == "miniconda3" || name == "Parallels" || name == "VirtualBox VMs" {
					return filepath.SkipDir
				}
			}
			if name == "node_modules" || name == ".git" || name == ".venv" || name == "venv" {
				return filepath.SkipDir
			}
			if name == leafName && strings.HasSuffix(cleanP, targetSuffix) {
				results = append(results, cleanP)
				return filepath.SkipDir
			}
			if depth >= maxDepth {
				return filepath.SkipDir
			}
			return nil
		})
	}
	return results
}

func (e *Engine) scanOrphans(ctx context.Context) []CleanItem {
	active := e.collectActiveBundles()
	cutoff := e.Now().AddDate(0, 0, -OrphanAgeDays)

	type scanLoc struct {
		dir    string
		label  string
		suffix string
	}
	locs := []scanLoc{
		{filepath.Join(e.HomeDir, "Library", "Caches"), "孤儿缓存", ""},
		{filepath.Join(e.HomeDir, "Library", "Logs"), "孤儿日志", ""},
		{filepath.Join(e.HomeDir, "Library", "Saved Application State"), "孤儿窗口状态", ".savedState"},
		{filepath.Join(e.HomeDir, "Library", "WebKit"), "孤儿网页数据", ""},
		{filepath.Join(e.HomeDir, "Library", "HTTPStorages"), "孤儿 HTTP 存储", ""},
		{filepath.Join(e.HomeDir, "Library", "Cookies"), "孤儿 Cookie", ".binarycookies"},
	}

	var items []CleanItem
	for _, loc := range locs {
		if ctx.Err() != nil {
			break
		}
		entries, err := os.ReadDir(loc.dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if loc.suffix != "" {
				if !strings.HasSuffix(name, loc.suffix) {
					continue
				}
			} else if !hasBundlePrefix(name) {
				continue
			}

			bundleID := strings.TrimSuffix(name, loc.suffix)
			lowID := strings.ToLower(bundleID)
			if active[lowID] {
				continue
			}
			if e.Guard != nil && e.Guard.IsOrphanProtected(bundleID) {
				continue
			}

			fullPath := filepath.Join(loc.dir, name)
			if e.Guard != nil {
				if _, verr := e.Guard.Validate(fullPath, safety.ModeClean); verr != nil {
					continue
				}
			}

			info, ierr := os.Lstat(fullPath)
			if ierr != nil {
				continue
			}
			// Must be 60+ days inactive by access time (or mtime fallback).
			atime := macos.AccessTime(info)
			if atime.After(cutoff) {
				continue
			}

			sz, count, _, partial := measurePathSize(ctx, fullPath, perDirMeasureBudget)
			if sz <= 0 {
				continue
			}

			items = append(items, CleanItem{
				ID:          "orphan:" + fullPath,
				RuleID:      "orphan-app-data",
				Category:    "孤儿应用残留",
				Name:        bundleID + " · " + loc.label,
				Path:        fullPath,
				DisplayPath: e.displayPath(fullPath),
				Bytes:       sz,
				Partial:     partial,
				FileCount:   count,
				Safety:      core.SafetyReview,
				Description: "未检测到对应已安装应用且超过 60 天未访问，确认不再需要后再清理",
				Selected:    false, // PRD: Review items default unselected
			})
		}
	}
	return items
}

func (e *Engine) collectActiveBundles() map[string]bool {
	active := make(map[string]bool)

	// Installed .app bundles in /Applications and ~/Applications (depth 2)
	for _, root := range e.AppDirs {
		rootDepth := strings.Count(filepath.Clean(root), string(filepath.Separator))
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			if strings.HasSuffix(d.Name(), ".app") {
				if bid := readBundleID(p); bid != "" {
					active[strings.ToLower(bid)] = true
				}
				return filepath.SkipDir
			}
			depth := strings.Count(filepath.Clean(p), string(filepath.Separator)) - rootDepth
			if depth >= 2 {
				return filepath.SkipDir
			}
			return nil
		})
	}

	// Running applications
	if e.Guard != nil && e.Guard.Processes != nil {
		for bid := range e.Guard.Processes.RunningBundleIDs() {
			active[strings.ToLower(bid)] = true
		}
	}

	// LaunchAgents plists
	for _, laDir := range []string{
		filepath.Join(e.HomeDir, "Library", "LaunchAgents"),
		"/Library/LaunchAgents",
	} {
		if entries, err := os.ReadDir(laDir); err == nil {
			for _, ent := range entries {
				if strings.HasSuffix(ent.Name(), ".plist") {
					active[strings.ToLower(strings.TrimSuffix(ent.Name(), ".plist"))] = true
				}
			}
		}
	}
	return active
}

func (e *Engine) groupItems(items []CleanItem, skippedFDA bool) *ScanResult {
	byCat := make(map[string]*CategoryGroup)
	order := []string{
		"用户基础缓存与日志",
		"macOS 系统与沙盒缓存",
		"浏览器缓存",
		"常用应用与国产软件缓存",
		"开发与构建缓存",
		"深度系统缓存",
		"闲置项目构建产物（需确认）",
		"通讯软件媒体缓存（需确认）",
		"高重建成本开发与 AI 缓存",
		"下载目录安装包（需确认）",
		"Time Machine 本地快照（需确认）",
		"孤儿应用残留",
		"废纸篓与挂载卷",
		"仅提示项（系统数据透视）",
	}

	var totalBytes int64
	for _, it := range items {
		g, ok := byCat[it.Category]
		if !ok {
			g = &CategoryGroup{Name: it.Category, Safety: it.Safety}
			byCat[it.Category] = g
		}
		g.Items = append(g.Items, it)
		g.TotalBytes += it.Bytes
		if it.Safety != core.SafetyManual {
			totalBytes += it.Bytes
		}
	}

	var groups []CategoryGroup
	seen := make(map[string]bool)
	for _, cat := range order {
		if g, ok := byCat[cat]; ok && len(g.Items) > 0 {
			sort.Slice(g.Items, func(i, j int) bool { return g.Items[i].Bytes > g.Items[j].Bytes })
			groups = append(groups, *g)
			seen[cat] = true
		}
	}
	for cat, g := range byCat {
		if !seen[cat] && len(g.Items) > 0 {
			sort.Slice(g.Items, func(i, j int) bool { return g.Items[i].Bytes > g.Items[j].Bytes })
			groups = append(groups, *g)
		}
	}

	return &ScanResult{
		Groups:     groups,
		TotalBytes: totalBytes,
		TotalItems: len(items),
		SkippedFDA: skippedFDA,
		ScannedAt:  e.Now(),
	}
}

// Execute performs direct deletion of selected items with pre-delete process checks,
// safety re-validation, cancellation support, and on-demand single admin prompt for system items.
func (e *Engine) Execute(ctx context.Context, selected []CleanItem, progress ProgressCallback) *CleanSummary {
	// Force fresh live process snapshot right before deletion so recently launched apps are never touched.
	if e.Guard != nil {
		if inv, ok := e.Guard.Processes.(interface{ Invalidate() }); ok {
			inv.Invalidate()
		}
	}
	summary := &CleanSummary{}
	var privTasks []macos.PrivTask
	privItemsByID := make(map[string]CleanItem)
	ranCommands := make(map[string]bool)

	total := len(selected)
	done := 0

	for _, it := range selected {
		if ctx.Err() != nil {
			summary.Cancelled = true
			break
		}
		if it.Safety == core.SafetyManual || it.Safety == core.SafetyBlocked {
			continue
		}

		res := core.ItemResult{
			ID:         it.ID,
			Name:       it.Name,
			Path:       it.Path,
			Bytes:      it.Bytes,
			FinishedAt: e.Now(),
		}

		// Special case: Time Machine local snapshot deletion via tmutil (batched into privileged manifest).
		if it.SnapshotTS != "" {
			if !macos.IsValidSnapshotTimestamp(it.SnapshotTS) {
				res.Status = core.StatusSkipped
				res.Reason = core.ReasonProtected
				res.Detail = "无效的时间机器快照时间戳"
				summary.Skipped = append(summary.Skipped, res)
				done++
				continue
			}
			privTasks = append(privTasks, macos.PrivTask{
				ID:     it.ID,
				Name:   it.Name,
				Path:   it.SnapshotTS,
				Bytes:  it.Bytes,
				Action: macos.PrivActionDeleteSnapshot,
			})
			privItemsByID[it.ID] = it
			continue
		}

		// 1. Re-validate safety guard right before deletion.
		if e.Guard != nil {
			if reason, err := e.Guard.Validate(it.Path, safety.ModeClean); err != nil {
				res.Status = core.StatusSkipped
				res.Reason = reason
				res.Detail = err.Error()
				summary.Skipped = append(summary.Skipped, res)
				done++
				continue
			}

			// 2. Re-check running processes right before deletion (AC-CLEAN-02).
			owners := append([]string(nil), it.OwnerProcs...)
			if base := filepath.Base(it.Path); strings.Contains(base, ".") {
				owners = append(owners, base)
			}
			if runningName, ok := e.Guard.IsAnyOwnerRunning(owners); ok {
				res.Status = core.StatusSkipped
				res.Reason = core.ReasonRunning
				res.Detail = runningName + " 正在运行"
				summary.Skipped = append(summary.Skipped, res)
				done++
				continue
			}
		}

		// 3. Batch system-level items for single on-demand admin authorization.
		if it.NeedsAdmin {
			privTasks = append(privTasks, macos.PrivTask{
				ID:     it.ID,
				Name:   it.Name,
				Path:   it.Path,
				Bytes:  it.Bytes,
				Action: macos.PrivActionDelete,
				MinAge: it.MinAgeDays,
				Exts:   it.FileExts,
			})
			privItemsByID[it.ID] = it
			continue
		}

		// 4. Execute user-level direct deletion.
		if _, serr := os.Lstat(it.Path); errors.Is(serr, os.ErrNotExist) {
			res.Status = core.StatusSkipped
			res.Reason = core.ReasonMissing
			summary.Skipped = append(summary.Skipped, res)
			done++
			continue
		}

		if err := os.RemoveAll(it.Path); err != nil {
			res.Status = core.StatusFailed
			if errors.Is(err, os.ErrPermission) {
				res.Reason = core.ReasonPermission
			} else {
				res.Reason = core.ReasonCommandFailed
			}
			res.Detail = err.Error()
			summary.Failed = append(summary.Failed, res)
		} else {
			res.Status = core.StatusCleaned
			summary.Cleaned = append(summary.Cleaned, res)
			summary.FreedBytes += it.Bytes
		}

		// Optional associated CLI command (once per rule, e.g. brew cleanup with 60s timeout).
		if len(it.Command) > 0 && !ranCommands[it.RuleID] && e.RunCmd != nil {
			ranCommands[it.RuleID] = true
			timeout := time.Duration(it.TimeoutSec) * time.Second
			if timeout <= 0 {
				timeout = 60 * time.Second
			}
			if _, cerr := e.RunCmd(ctx, timeout, it.Command); cerr != nil && errors.Is(cerr, context.DeadlineExceeded) {
				summary.Failed = append(summary.Failed, core.ItemResult{
					ID:         it.RuleID + ":cmd",
					Name:       it.Name + " (CLI)",
					Path:       strings.Join(it.Command, " "),
					Status:     core.StatusFailed,
					Reason:     core.ReasonCommandTimeout,
					Detail:     "建议手动运行: " + strings.Join(it.Command, " "),
					FinishedAt: e.Now(),
				})
			}
		}

		done++
		if progress != nil {
			progress("clean", it.Name, summary.FreedBytes, done, total)
		}
	}

	// 5. Execute privileged system-level batch in one admin prompt (AC-CLEAN-03).
	if len(privTasks) > 0 && ctx.Err() == nil {
		if e.PrivExec == nil {
			for _, pt := range privTasks {
				summary.Failed = append(summary.Failed, core.ItemResult{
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
			manifest := macos.PrivManifest{
				HomeDir: e.HomeDir,
				Tasks:   privTasks,
			}
			results, err := e.PrivExec.Execute(manifest)
			if err != nil {
				reason := core.ReasonCommandFailed
				if errors.Is(err, macos.ErrAuthCancelled) {
					reason = core.ReasonAdminRequired
				}
				for _, pt := range privTasks {
					summary.Failed = append(summary.Failed, core.ItemResult{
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
				for _, r := range results {
					switch r.Status {
					case core.StatusCleaned:
						summary.Cleaned = append(summary.Cleaned, r)
						summary.FreedBytes += r.Bytes
					case core.StatusSkipped:
						summary.Skipped = append(summary.Skipped, r)
					default:
						summary.Failed = append(summary.Failed, r)
					}
					done++
					if progress != nil {
						progress("clean", r.Name, summary.FreedBytes, done, total)
					}
				}
			}
		}
	}

	// Persist audit record best-effort.
	allRes := make([]core.ItemResult, 0, len(summary.Cleaned)+len(summary.Skipped)+len(summary.Failed))
	allRes = append(allRes, summary.Cleaned...)
	allRes = append(allRes, summary.Skipped...)
	allRes = append(allRes, summary.Failed...)
	_ = core.WriteAuditLog(e.HomeDir, core.AuditRecord{
		Timestamp:  e.Now(),
		Module:     "clean",
		TotalFreed: summary.FreedBytes,
		Cancelled:  summary.Cancelled,
		Results:    allRes,
	})

	return summary
}

func (e *Engine) expandPath(p string) string {
	if p == "~" {
		return e.HomeDir
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(e.HomeDir, p[2:])
	}
	return p
}

func (e *Engine) displayPath(absPath string) string {
	clean := filepath.Clean(absPath)
	if strings.HasPrefix(clean, e.HomeDir+string(filepath.Separator)) {
		return "~" + strings.TrimPrefix(clean, e.HomeDir)
	}
	return clean
}

func measurePathSize(ctx context.Context, root string, budget time.Duration) (int64, int, bool, bool) {
	if ctx != nil && ctx.Err() != nil {
		return 0, 0, false, false
	}
	info, err := os.Lstat(root)
	if err != nil {
		return 0, 0, errors.Is(err, os.ErrPermission), false
	}
	if !info.IsDir() {
		return macos.PhysicalSize(info, nil), 1, false, false
	}
	seen := make(map[macos.FileKey]struct{})
	var total int64
	var count int
	var permErr bool
	var partial bool
	var deadline time.Time
	if budget > 0 {
		deadline = time.Now().Add(budget)
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if !deadline.IsZero() && count&511 == 0 && time.Now().After(deadline) {
			partial = true
			return fs.SkipAll
		}
		if werr != nil {
			if errors.Is(werr, os.ErrPermission) {
				permErr = true
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		fi, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		total += macos.PhysicalSize(fi, seen)
		count++
		return nil
	})
	return total, count, permErr, partial
}

func readBundleID(appPath string) string {
	raw, err := os.ReadFile(filepath.Join(appPath, "Contents", "Info.plist"))
	if err != nil {
		return ""
	}
	var data map[string]any
	if _, err := plist.Unmarshal(raw, &data); err != nil {
		return ""
	}
	if bid, ok := data["CFBundleIdentifier"].(string); ok {
		return strings.TrimSpace(bid)
	}
	return ""
}

func hasBundlePrefix(name string) bool {
	low := strings.ToLower(name)
	for _, p := range []string{"com.", "org.", "net.", "io.", "cn.", "ai.", "app.", "co.", "dev."} {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	return false
}
