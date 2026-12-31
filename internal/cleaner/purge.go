package cleaner

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	"macos-diskclean/internal/safety"
)

const (
	// DefaultStaleProjectDays protects active projects modified within the last 14 days.
	DefaultStaleProjectDays = 14
	// DefaultMinArtifactBytes skips tiny build directories to keep the review list high-signal.
	DefaultMinArtifactBytes = 10 * 1024 * 1024 // 10 MB
	// MinPurgeableHintBytes reports macOS Purgeable space when >= 100 MB.
	MinPurgeableHintBytes = 100 * 1024 * 1024 // 100 MB
)

// artifactSpec defines a build/dependency directory name and the manifest files that
// must exist in its parent project directory to prove it is genuinely a rebuildable artifact.
type artifactSpec struct {
	label     string
	manifests []string
	globMatch string // optional glob in projectDir (e.g. "*.xcodeproj")
}

var projectArtifactSpecs = map[string]artifactSpec{
	"node_modules": {
		label:     "Node.js 依赖目录",
		manifests: []string{"package.json"},
	},
	".next": {
		label:     "Next.js 构建缓存",
		manifests: []string{"package.json"},
	},
	"dist": {
		label:     "前端构建产物",
		manifests: []string{"package.json", "vite.config.ts", "vite.config.js", "tsconfig.json"},
	},
	"target": {
		label:     "Rust / Maven 构建产物",
		manifests: []string{"Cargo.toml", "pom.xml"},
	},
	".venv": {
		label:     "Python 虚拟环境",
		manifests: []string{"pyproject.toml", "requirements.txt", "setup.py", "Pipfile", "uv.lock"},
	},
	"venv": {
		label:     "Python 虚拟环境",
		manifests: []string{"pyproject.toml", "requirements.txt", "setup.py", "Pipfile"},
	},
	"build": {
		label:     "项目构建输出目录",
		manifests: []string{"package.json", "build.gradle", "build.gradle.kts", "CMakeLists.txt", "pyproject.toml", "pubspec.yaml", "Makefile"},
		globMatch: "*.xcodeproj",
	},
}

// defaultProjectRoots returns common developer workspace directories under homeDir that exist on disk.
func (e *Engine) resolveProjectRoots() []string {
	if e.ProjectRoots != nil {
		return e.ProjectRoots
	}
	candidates := []string{
		filepath.Join(e.HomeDir, "Documents", "git"),
		filepath.Join(e.HomeDir, "Projects"),
		filepath.Join(e.HomeDir, "Code"),
		filepath.Join(e.HomeDir, "Workspace"),
		filepath.Join(e.HomeDir, "Developer"),
		filepath.Join(e.HomeDir, "Desktop"),
	}
	var out []string
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			out = append(out, c)
		}
	}
	return out
}

type staleCandidate struct {
	artifactPath string
	projectDir   string
	artifactName string
	spec         artifactSpec
	lastActive   time.Time
	idleDays     int
}

// scanStaleProjectArtifacts discovers rebuildable build/dependency directories inside
// projects that have not been modified for >= StaleProjectDays.
func (e *Engine) scanStaleProjectArtifacts(ctx context.Context) []CleanItem {
	roots := e.resolveProjectRoots()
	if len(roots) == 0 {
		return nil
	}

	staleDays := e.StaleProjectDays
	if staleDays <= 0 {
		staleDays = DefaultStaleProjectDays
	}
	minBytes := e.MinArtifactBytes
	if minBytes <= 0 {
		minBytes = DefaultMinArtifactBytes
	}
	now := e.Now()
	cutoff := now.AddDate(0, 0, -staleDays)

	var candidates []staleCandidate
	seenArtifacts := make(map[string]bool)
	projectActivityCache := make(map[string]time.Time)

	for _, root := range roots {
		if ctx.Err() != nil {
			break
		}
		cleanRoot := filepath.Clean(root)
		rootDepth := strings.Count(cleanRoot, string(filepath.Separator))

		_ = filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil || !d.IsDir() {
				return nil
			}
			cleanP := filepath.Clean(p)
			depth := strings.Count(cleanP, string(filepath.Separator)) - rootDepth
			name := d.Name()

			if depth == 0 {
				return nil
			}

			// Never descend into VCS metadata or OS app bundles.
			if name == ".git" || strings.HasSuffix(name, ".app") || strings.HasSuffix(name, ".xcodeproj") || strings.HasSuffix(name, ".xcworkspace") {
				return filepath.SkipDir
			}

			if spec, ok := projectArtifactSpecs[name]; ok {
				projectDir := filepath.Dir(cleanP)
				if !seenArtifacts[cleanP] && hasProjectManifest(projectDir, spec) {
					seenArtifacts[cleanP] = true
					lastMod, cached := projectActivityCache[projectDir]
					if !cached {
						lastMod = projectLastActivity(projectDir)
						projectActivityCache[projectDir] = lastMod
					}
					if !lastMod.IsZero() && lastMod.Before(cutoff) {
						idleDays := int(now.Sub(lastMod).Hours() / 24)
						candidates = append(candidates, staleCandidate{
							artifactPath: cleanP,
							projectDir:   projectDir,
							artifactName: name,
							spec:         spec,
							lastActive:   lastMod,
							idleDays:     idleDays,
						})
					}
				}
				// Always prune build directories regardless of age so we never walk inside node_modules/.venv.
				return filepath.SkipDir
			}

			// Skip other hidden directories beyond depth 1 (e.g. .idea, .vscode, .cache).
			if strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			if depth >= 5 {
				return filepath.SkipDir
			}
			return nil
		})
	}

	if len(candidates) == 0 {
		return nil
	}

	// Measure candidate artifact sizes concurrently with per-dir soft budget.
	var (
		mu    sync.Mutex
		items []CleanItem
		wg    sync.WaitGroup
		sem   = make(chan struct{}, 8)
	)
	for _, cand := range candidates {
		if ctx.Err() != nil {
			break
		}
		c := cand
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			if e.Guard != nil {
				if _, verr := e.Guard.Validate(c.artifactPath, safety.ModeClean); verr != nil {
					return
				}
			}
			sz, count, _, partial := measurePathSize(ctx, c.artifactPath, perDirMeasureBudget)
			if ctx.Err() != nil || sz < minBytes {
				return
			}
			projName := filepath.Base(c.projectDir)
			desc := fmt.Sprintf("项目上次改动于 %s（%d 天前），重新安装依赖或构建即可恢复",
				c.lastActive.Format("2006-01-02"), c.idleDays)
			item := CleanItem{
				ID:          "purge:" + c.artifactPath,
				RuleID:      "purge-stale-project-artifacts",
				Category:    "闲置项目构建产物（需确认）",
				Name:        fmt.Sprintf("%s/%s · %s", projName, c.artifactName, c.spec.label),
				Path:        c.artifactPath,
				DisplayPath: e.displayPath(c.artifactPath),
				Bytes:       sz,
				Partial:     partial,
				FileCount:   count,
				Safety:      core.SafetyReview,
				Description: desc,
				Selected:    false,
			}
			mu.Lock()
			items = append(items, item)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return items
}

func hasProjectManifest(projectDir string, spec artifactSpec) bool {
	for _, m := range spec.manifests {
		if _, err := os.Lstat(filepath.Join(projectDir, m)); err == nil {
			return true
		}
	}
	if spec.globMatch != "" {
		if matches, _ := filepath.Glob(filepath.Join(projectDir, spec.globMatch)); len(matches) > 0 {
			return true
		}
	}
	return false
}

// projectLastActivity estimates when a project was last actively worked on,
// ignoring build/artifact directories so their own timestamps do not mask recent code edits.
func projectLastActivity(projectDir string) time.Time {
	var latest time.Time
	update := func(t time.Time) {
		if t.After(latest) {
			latest = t
		}
	}

	// Check Git HEAD and index first — fast and authoritative for git repositories.
	for _, gitFile := range []string{
		filepath.Join(projectDir, ".git", "index"),
		filepath.Join(projectDir, ".git", "HEAD"),
		filepath.Join(projectDir, ".git", "FETCH_HEAD"),
	} {
		if info, err := os.Stat(gitFile); err == nil {
			update(info.ModTime())
		}
	}

	entries, err := os.ReadDir(projectDir)
	if err != nil {
		return latest
	}
	for _, entry := range entries {
		name := entry.Name()
		if _, isArtifact := projectArtifactSpecs[name]; isArtifact {
			continue
		}
		if name == ".git" || name == ".DS_Store" {
			continue
		}
		if info, ierr := entry.Info(); ierr == nil {
			update(info.ModTime())
		}
		// Check 1 level deeper inside common source directories (src/, app/, cmd/, internal/, pkg/, lib/).
		if entry.IsDir() && isCommonSourceDir(name) {
			subEntries, serr := os.ReadDir(filepath.Join(projectDir, name))
			if serr == nil {
				for _, se := range subEntries {
					if sinfo, sierr := se.Info(); sierr == nil {
						update(sinfo.ModTime())
					}
				}
			}
		}
	}
	return latest
}

func isCommonSourceDir(name string) bool {
	switch name {
	case "src", "app", "cmd", "internal", "pkg", "lib", "pages", "components", "server", "client", "frontend", "backend":
		return true
	default:
		return false
	}
}

// scanTimeMachineSnapshots queries local APFS Time Machine snapshots on /.
func (e *Engine) scanTimeMachineSnapshots(ctx context.Context) []CleanItem {
	listFn := e.ListSnapshots
	if listFn == nil {
		listFn = macos.ListLocalTimeMachineSnapshots
	}
	snaps, err := listFn(ctx)
	if err != nil || len(snaps) == 0 {
		return nil
	}
	items := make([]CleanItem, 0, len(snaps))
	for _, sn := range snaps {
		items = append(items, CleanItem{
			ID:          "tm-snapshot:" + sn.Timestamp,
			RuleID:      "tm-local-snapshots",
			Category:    "Time Machine 本地快照（需确认）",
			Name:        "本地时间机器快照 · " + sn.Timestamp,
			Path:        "tmutil://" + sn.FullName,
			DisplayPath: sn.FullName,
			Bytes:       0,
			Safety:      core.SafetyReview,
			NeedsAdmin:  true,
			SnapshotTS:  sn.Timestamp,
			Description: "系统自动保存的本机 APFS 临时恢复点，删除不影响外接时间机器备份磁盘",
			Selected:    false,
		})
	}
	return items
}

// scanSystemDataPurgeable exposes macOS Purgeable space as a transparent manual-insight item.
func (e *Engine) scanSystemDataPurgeable() []CleanItem {
	usageFn := e.DiskUsageFn
	if usageFn == nil {
		usageFn = func() (core.DiskUsage, error) { return macos.QueryDiskUsage("/") }
	}
	u, err := usageFn()
	if err != nil || u.PurgeableBytes < MinPurgeableHintBytes {
		return nil
	}
	return []CleanItem{
		{
			ID:          "manual:system-purgeable",
			RuleID:      "manual-system-purgeable",
			Category:    "仅提示项（系统数据透视）",
			Name:        "macOS 可清除空间（Purgeable）",
			Path:        "system://purgeable",
			DisplayPath: "系统自动管理空间",
			Bytes:       int64(u.PurgeableBytes),
			Safety:      core.SafetyManual,
			Description: "由 macOS 管理的本地缓存与快照占用",
			ManualHint:  "空间不足时 macOS 会自动回收释放，通常无需手动清理",
			Selected:    false,
		},
	}
}
