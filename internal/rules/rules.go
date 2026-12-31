package rules

import (
	"embed"
	"encoding/json"
	"path/filepath"
	"strings"

	"macos-diskclean/internal/core"
)

//go:embed clean_rules.json folder_notes.json
var embeddedFS embed.FS

// CleanRule defines a single data-driven cleanup rule migrated from Mole's strategy.
type CleanRule struct {
	ID            string           `json:"id"`
	Category      string           `json:"category"`
	Name          string           `json:"name"`
	Paths         []string         `json:"paths,omitempty"`
	FindDirName   string           `json:"find_dir_name,omitempty"`   // e.g. ".next/cache", "__pycache__", "Service Worker/CacheStorage"
	FindRoots     []string         `json:"find_roots,omitempty"`      // roots for FindDirName
	FindMaxDepth  int              `json:"find_max_depth,omitempty"`  // depth limit for project scans
	FileExts      []string         `json:"file_exts,omitempty"`       // e.g. [".cache",".tmp",".log"]
	MinAgeDays    int              `json:"min_age_days,omitempty"`    // e.g. 7 for /tmp and /Library/Caches
	MinBytes      int64            `json:"min_bytes,omitempty"`       // e.g. 100MB for iOS backup manual hint
	Command       []string         `json:"command,omitempty"`         // optional CLI command (e.g. brew cleanup)
	TimeoutSec    int              `json:"timeout_sec,omitempty"`     // command timeout (e.g. 60s)
	Safety        core.SafetyLevel `json:"safety"`
	NeedsAdmin    bool             `json:"needs_admin,omitempty"`
	NeedsFDA      bool             `json:"needs_fda,omitempty"`
	OwnerProcs    []string         `json:"owner_procs,omitempty"`     // process names/bundle IDs that lock this rule
	Description   string           `json:"description,omitempty"`
	ManualHint    string           `json:"manual_hint,omitempty"`
	ExcludeSubstr []string         `json:"exclude_substr,omitempty"`
}

// FolderNote provides human-readable Chinese context and deletion risk for a path.
type FolderNote struct {
	Path        string `json:"path"`
	Description string `json:"description"`
	Risk        string `json:"risk"` // "low", "medium", "high"
}

// LoadCleanRules parses the embedded clean_rules.json.
func LoadCleanRules() ([]CleanRule, error) {
	data, err := embeddedFS.ReadFile("clean_rules.json")
	if err != nil {
		return nil, err
	}
	var list []CleanRule
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// FolderNoteIndex allows O(1) lookup by normalized path (with ~ prefix).
type FolderNoteIndex struct {
	byPath map[string]FolderNote
}

// LoadFolderNotes loads embedded folder_notes.json into an index.
func LoadFolderNotes() (*FolderNoteIndex, error) {
	data, err := embeddedFS.ReadFile("folder_notes.json")
	if err != nil {
		return nil, err
	}
	var list []FolderNote
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	idx := &FolderNoteIndex{byPath: make(map[string]FolderNote, len(list))}
	for _, n := range list {
		idx.byPath[filepath.Clean(n.Path)] = n
	}
	return idx, nil
}

// Lookup finds the most specific Chinese description for absPath.
func (idx *FolderNoteIndex) Lookup(absPath, homeDir string) (FolderNote, bool) {
	if idx == nil {
		return FolderNote{}, false
	}
	clean := filepath.Clean(absPath)
	if n, ok := idx.byPath[clean]; ok {
		return n, true
	}
	if homeDir != "" {
		cleanHome := filepath.Clean(homeDir)
		if clean == cleanHome {
			if n, ok := idx.byPath["~"]; ok {
				return n, true
			}
		} else if strings.HasPrefix(clean, cleanHome+string(filepath.Separator)) {
			rel := "~" + strings.TrimPrefix(clean, cleanHome)
			if n, ok := idx.byPath[rel]; ok {
				return n, true
			}
		}
	}
	return FolderNote{}, false
}
