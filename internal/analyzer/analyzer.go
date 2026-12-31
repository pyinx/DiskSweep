package analyzer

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

	"macos-diskclean/internal/core"
	"macos-diskclean/internal/macos"
	"macos-diskclean/internal/rules"
	"macos-diskclean/internal/safety"
)

// EntryState describes sizing and permission state for a directory entry.
type EntryState string

const (
	StateReady           EntryState = "ready"
	StateCalculating     EntryState = "calculating"
	StatePartial         EntryState = "partial"
	StateNeedsFDA        EntryState = "needs_fda"
	StateSystemProtected EntryState = "system_protected"
)

// EntryKind classifies display icon and type label.
type EntryKind string

const (
	KindFolder       EntryKind = "文件夹"
	KindHiddenFolder EntryKind = "隐藏文件夹"
	KindApp          EntryKind = "应用 / 安装包"
	KindVideo        EntryKind = "视频"
	KindImage        EntryKind = "图片"
	KindAudio        EntryKind = "音频"
	KindArchive      EntryKind = "压缩包"
	KindDiskImage    EntryKind = "磁盘镜像"
	KindDocument     EntryKind = "文档"
	KindDeveloper    EntryKind = "开发文件"
	KindOther        EntryKind = "其他"
)

// DirEntry represents one row in the Analyzer directory listing.
type DirEntry struct {
	Name            string     `json:"name"`
	Path            string     `json:"path"`
	IsDir           bool       `json:"is_dir"`
	Kind            EntryKind  `json:"kind"`
	Bytes           int64      `json:"bytes"`
	State           EntryState `json:"state"`
	ModTime         time.Time  `json:"mod_time"`
	UnusedOverYear  bool       `json:"unused_over_year"`
	Note            string     `json:"note,omitempty"`
	Risk            string     `json:"risk,omitempty"` // "low", "medium", "high"
	ProtectedTopDir bool       `json:"protected_top_dir"`
	InTrash         bool       `json:"in_trash"`
}

// DirSnapshot is the view state of a single browsed directory.
type DirSnapshot struct {
	Path            string     `json:"path"`
	TotalBytes      int64      `json:"total_bytes"`
	PendingCount    int        `json:"pending_count"`
	Note            string     `json:"note,omitempty"`
	Risk            string     `json:"risk,omitempty"`
	InTrash         bool       `json:"in_trash"`
	Entries         []DirEntry `json:"entries"`
	ScannedAt       time.Time  `json:"scanned_at"`
}

// Engine manages concurrent directory sizing, caching, Chinese folder notes, and safe Trash/Delete.
type Engine struct {
	HomeDir   string
	Guard     *safety.Guard
	Notes     *rules.FolderNoteIndex
	TrashFunc func(absPath string) (string, error)
	Now       func() time.Time

	mu    sync.RWMutex
	cache map[string]cachedSize
}

type cachedSize struct {
	bytes int64
	state EntryState
	at    time.Time
}

// NewEngine initializes an Analyzer engine with embedded Chinese folder notes.
func NewEngine(homeDir string, guard *safety.Guard) (*Engine, error) {
	if homeDir == "" {
		var err error
		homeDir, err = os.UserHomeDir()
		if err != nil {
			return nil, err
		}
	}
	notes, err := rules.LoadFolderNotes()
	if err != nil {
		return nil, err
	}
	return &Engine{
		HomeDir:   filepath.Clean(homeDir),
		Guard:     guard,
		Notes:     notes,
		TrashFunc: macos.MoveToTrash,
		Now:       time.Now,
		cache:     make(map[string]cachedSize),
	}, nil
}

// ScanDir lists immediate children of dirPath, computes sizes concurrently with progressive updates,
// and calls onUpdate whenever a batch of entries finishes sizing.
func (e *Engine) ScanDir(ctx context.Context, dirPath string, forceRefresh bool, onUpdate func(*DirSnapshot)) (*DirSnapshot, error) {
	cleanDir := filepath.Clean(dirPath)
	rawEntries, err := os.ReadDir(cleanDir)
	if err != nil {
		return nil, err
	}

	now := e.Now()
	yearAgo := now.AddDate(-1, 0, 0)
	inTrashDir := e.isTrashOrInside(cleanDir)

	snap := &DirSnapshot{
		Path:      cleanDir,
		InTrash:   inTrashDir,
		Entries:   make([]DirEntry, 0, len(rawEntries)),
		ScannedAt: now,
	}
	if note, ok := e.Notes.Lookup(cleanDir, e.HomeDir); ok {
		snap.Note = note.Description
		snap.Risk = note.Risk
	}

	type pendingJob struct {
		idx  int
		path string
	}
	var jobs []pendingJob

	for _, de := range rawEntries {
		name := de.Name()
		fullPath := filepath.Join(cleanDir, name)

		// When browsing "/", skip macOS immutable/virtual system areas per PRD.
		if cleanDir == "/" && isSkippedRootSystemDir(name) {
			snap.Entries = append(snap.Entries, DirEntry{
				Name:            name,
				Path:            fullPath,
				IsDir:           true,
				Kind:            KindFolder,
				State:           StateSystemProtected,
				Note:            "macOS 系统与隐藏区域，分析已跳过",
				Risk:            "high",
				ProtectedTopDir: true,
			})
			continue
		}

		info, lerr := os.Lstat(fullPath)
		isDir := de.IsDir()
		var modTime time.Time
		if lerr == nil {
			modTime = info.ModTime()
		}

		entry := DirEntry{
			Name:            name,
			Path:            fullPath,
			IsDir:           isDir,
			Kind:            classifyKind(name, isDir),
			ModTime:         modTime,
			UnusedOverYear:  !modTime.IsZero() && modTime.Before(yearAgo),
			ProtectedTopDir: e.Guard != nil && e.Guard.IsProtectedTopDir(fullPath),
			InTrash:         e.Guard != nil && e.Guard.IsInsideUserTrash(fullPath),
		}
		if note, ok := e.Notes.Lookup(fullPath, e.HomeDir); ok {
			entry.Note = note.Description
			entry.Risk = note.Risk
		}

		if !isDir {
			if lerr == nil {
				entry.Bytes = macos.PhysicalSize(info, nil)
				entry.State = StateReady
				snap.TotalBytes += entry.Bytes
			} else if errors.Is(lerr, os.ErrPermission) {
				entry.State = StateNeedsFDA
			}
			snap.Entries = append(snap.Entries, entry)
			continue
		}

		// Directory: check cache unless forceRefresh
		if !forceRefresh {
			e.mu.RLock()
			cs, ok := e.cache[fullPath]
			e.mu.RUnlock()
			if ok && now.Sub(cs.at) < 5*time.Minute {
				entry.Bytes = cs.bytes
				entry.State = cs.state
				snap.TotalBytes += cs.bytes
				snap.Entries = append(snap.Entries, entry)
				continue
			}
		}

		entry.State = StateCalculating
		idx := len(snap.Entries)
		snap.Entries = append(snap.Entries, entry)
		snap.PendingCount++
		jobs = append(jobs, pendingJob{idx: idx, path: fullPath})
	}

	sortEntries(snap.Entries)
	if onUpdate != nil {
		onUpdate(cloneSnapshot(snap))
	}

	if len(jobs) == 0 {
		return snap, nil
	}

	// Re-map job path -> live index because we re-sort on updates.
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	var mu sync.Mutex
	lastEmit := time.Now()

	for _, job := range jobs {
		if ctx.Err() != nil {
			break
		}
		targetPath := job.path
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}

			sz, st := e.measureDir(ctx, targetPath)

			e.mu.Lock()
			e.cache[targetPath] = cachedSize{bytes: sz, state: st, at: e.Now()}
			e.mu.Unlock()

			mu.Lock()
			for i := range snap.Entries {
				if snap.Entries[i].Path == targetPath {
					snap.Entries[i].Bytes = sz
					snap.Entries[i].State = st
					break
				}
			}
			snap.TotalBytes += sz
			if snap.PendingCount > 0 {
				snap.PendingCount--
			}
			shouldEmit := onUpdate != nil && (snap.PendingCount == 0 || time.Since(lastEmit) >= 120*time.Millisecond)
			var copySnap *DirSnapshot
			if shouldEmit {
				sortEntries(snap.Entries)
				copySnap = cloneSnapshot(snap)
				lastEmit = time.Now()
			}
			mu.Unlock()

			if copySnap != nil {
				onUpdate(copySnap)
			}
		}()
	}
	wg.Wait()

	sortEntries(snap.Entries)
	snap.ScannedAt = e.Now()
	if onUpdate != nil && ctx.Err() == nil {
		onUpdate(cloneSnapshot(snap))
	}
	return snap, ctx.Err()
}

// TrashItem moves an analyzer entry to Trash after validating against protected top directories.
func (e *Engine) TrashItem(absPath string) (core.ItemResult, error) {
	clean := filepath.Clean(absPath)
	res := core.ItemResult{
		ID:         "analyze-trash:" + clean,
		Name:       filepath.Base(clean),
		Path:       clean,
		FinishedAt: e.Now(),
	}
	if e.Guard != nil {
		if reason, err := e.Guard.Validate(clean, safety.ModeAnalyzeTrash); err != nil {
			res.Status = core.StatusSkipped
			res.Reason = reason
			res.Detail = err.Error()
			return res, err
		}
	}
	sz, _ := e.measureDir(context.Background(), clean)
	res.Bytes = sz

	trashPath, err := e.TrashFunc(clean)
	if err != nil {
		res.Status = core.StatusFailed
		res.Reason = core.ReasonPermission
		res.Detail = err.Error()
		return res, err
	}

	e.invalidateAncestors(clean)
	res.Status = core.StatusTrashed
	res.TrashPath = trashPath
	return res, nil
}

// DeletePermanently deletes an item that is strictly inside ~/.Trash (PRD AC-ANALYZE-02).
func (e *Engine) DeletePermanently(absPath string) (core.ItemResult, error) {
	clean := filepath.Clean(absPath)
	res := core.ItemResult{
		ID:         "analyze-permdel:" + clean,
		Name:       filepath.Base(clean),
		Path:       clean,
		FinishedAt: e.Now(),
	}
	if e.Guard != nil {
		if reason, err := e.Guard.Validate(clean, safety.ModeAnalyzePermDel); err != nil {
			res.Status = core.StatusSkipped
			res.Reason = reason
			res.Detail = err.Error()
			return res, err
		}
	}
	sz, _ := e.measureDir(context.Background(), clean)
	res.Bytes = sz

	if err := os.RemoveAll(clean); err != nil {
		res.Status = core.StatusFailed
		res.Reason = core.ReasonPermission
		res.Detail = err.Error()
		return res, err
	}
	e.invalidateAncestors(clean)
	res.Status = core.StatusCleaned
	return res, nil
}

func (e *Engine) invalidateAncestors(absPath string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	cur := filepath.Clean(absPath)
	for {
		delete(e.cache, cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
}

func (e *Engine) measureDir(ctx context.Context, root string) (int64, EntryState) {
	info, err := os.Lstat(root)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return 0, StateNeedsFDA
		}
		return 0, StateReady
	}
	if !info.IsDir() {
		return macos.PhysicalSize(info, nil), StateReady
	}

	// Quick top readability check
	if _, rerr := os.ReadDir(root); errors.Is(rerr, os.ErrPermission) {
		return 0, StateNeedsFDA
	}

	seen := make(map[macos.FileKey]struct{})
	var total int64
	var hadPermErr bool
	var timedOut bool
	var count int
	deadline := time.Now().Add(5 * time.Second)
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if count&511 == 0 && time.Now().After(deadline) {
			timedOut = true
			return fs.SkipAll
		}
		if werr != nil {
			if errors.Is(werr, os.ErrPermission) {
				hadPermErr = true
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
	if hadPermErr || timedOut {
		return total, StatePartial
	}
	return total, StateReady
}

func (e *Engine) isTrashOrInside(cleanDir string) bool {
	trashRoot := filepath.Join(e.HomeDir, ".Trash")
	return cleanDir == trashRoot || strings.HasPrefix(cleanDir, trashRoot+string(filepath.Separator))
}

func isSkippedRootSystemDir(name string) bool {
	switch name {
	case "System", "private", "var", "dev", "Volumes", "cores", "net", "home", ".vol":
		return true
	}
	return false
}

func classifyKind(name string, isDir bool) EntryKind {
	if isDir {
		if strings.HasSuffix(strings.ToLower(name), ".app") {
			return KindApp
		}
		if strings.HasPrefix(name, ".") {
			return KindHiddenFolder
		}
		return KindFolder
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".mp4", ".mov", ".mkv", ".avi", ".webm", ".m4v":
		return KindVideo
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".svg", ".raw", ".psd":
		return KindImage
	case ".mp3", ".wav", ".flac", ".m4a", ".aac", ".ogg":
		return KindAudio
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar", ".zst":
		return KindArchive
	case ".dmg", ".iso", ".pkg", ".sparsebundle", ".sparseimage":
		return KindDiskImage
	case ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".md", ".txt", ".pages", ".key":
		return KindDocument
	case ".go", ".py", ".js", ".ts", ".tsx", ".rs", ".swift", ".c", ".cpp", ".h", ".java", ".json", ".yaml", ".yml", ".sql", ".db", ".sqlite":
		return KindDeveloper
	default:
		return KindOther
	}
}

func sortEntries(entries []DirEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Bytes != entries[j].Bytes {
			return entries[i].Bytes > entries[j].Bytes
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
}

func cloneSnapshot(s *DirSnapshot) *DirSnapshot {
	cp := *s
	cp.Entries = make([]DirEntry, len(s.Entries))
	copy(cp.Entries, s.Entries)
	return &cp
}
