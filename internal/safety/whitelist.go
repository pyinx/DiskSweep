package safety

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// WhitelistSource indicates where a whitelist entry came from.
type WhitelistSource string

const (
	SourceManual    WhitelistSource = "manual"
	SourceCleanView WhitelistSource = "clean_view"
	SourceMole      WhitelistSource = "mole_import"
)

// WhitelistEntry represents a single user-configured exclusion rule.
type WhitelistEntry struct {
	Pattern string          `json:"pattern"`
	Source  WhitelistSource `json:"source"`
	AddedAt time.Time       `json:"added_at"`
}

// WhitelistStore persists and validates user whitelist entries.
type WhitelistStore struct {
	mu       sync.RWMutex
	filePath string
	homeDir  string
	entries  []WhitelistEntry
}

// NewWhitelistStore initializes a whitelist store at configPath (defaults to ~/.config/macos-diskclean/whitelist.json).
// If configPath does not exist and ~/.config/mole/whitelist exists, existing patterns are imported once.
func NewWhitelistStore(homeDir, configPath string) (*WhitelistStore, error) {
	if homeDir == "" {
		var err error
		homeDir, err = os.UserHomeDir()
		if err != nil {
			return nil, err
		}
	}
	if configPath == "" {
		configPath = filepath.Join(homeDir, ".config", "macos-diskclean", "whitelist.json")
	}
	ws := &WhitelistStore{
		filePath: configPath,
		homeDir:  filepath.Clean(homeDir),
	}
	if err := ws.load(); err != nil {
		return nil, err
	}
	return ws, nil
}

func (ws *WhitelistStore) load() error {
	ws.mu.Lock()
	defer ws.mu.Unlock()

	data, err := os.ReadFile(ws.filePath)
	if err == nil {
		var list []WhitelistEntry
		if err := json.Unmarshal(data, &list); err != nil {
			return err
		}
		ws.entries = list
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	// First run: import existing ~/.config/mole/whitelist if present.
	molePath := filepath.Join(ws.homeDir, ".config", "mole", "whitelist")
	if raw, merr := os.ReadFile(molePath); merr == nil {
		now := time.Now()
		for _, line := range strings.Split(string(raw), "\n") {
			p := strings.TrimSpace(line)
			if p == "" || strings.HasPrefix(p, "#") {
				continue
			}
			if ValidateWhitelistPattern(p, ws.homeDir) == nil {
				ws.entries = append(ws.entries, WhitelistEntry{
					Pattern: p,
					Source:  SourceMole,
					AddedAt: now,
				})
			}
		}
		if len(ws.entries) > 0 {
			_ = ws.saveLocked()
		}
	}
	return nil
}

func (ws *WhitelistStore) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(ws.filePath), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(ws.entries, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ws.filePath, data, 0o600)
}

// List returns a copy of all whitelist entries.
func (ws *WhitelistStore) List() []WhitelistEntry {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	out := make([]WhitelistEntry, len(ws.entries))
	copy(out, ws.entries)
	return out
}

// ValidateWhitelistPattern rejects empty or overly broad patterns such as "/" or "~".
func ValidateWhitelistPattern(pattern, homeDir string) error {
	p := strings.TrimSpace(pattern)
	if p == "" {
		return errors.New("白名单规则不能为空")
	}
	clean := filepath.Clean(p)
	cleanHome := filepath.Clean(homeDir)

	broad := map[string]bool{
		"/":          true,
		"/*":         true,
		"~":          true,
		"~/":         true,
		"~/*":        true,
		"*":          true,
		"**":         true,
		"**/*":       true,
		cleanHome:    true,
		cleanHome + "/*": true,
	}
	if broad[p] || broad[clean] {
		return errors.New("规则范围过大，禁止屏蔽整个根目录或用户主目录")
	}
	return nil
}

// Add validates, deduplicates, and persists a new whitelist rule.
func (ws *WhitelistStore) Add(pattern string, source WhitelistSource) error {
	p := strings.TrimSpace(pattern)
	if err := ValidateWhitelistPattern(p, ws.homeDir); err != nil {
		return err
	}
	ws.mu.Lock()
	defer ws.mu.Unlock()
	for _, e := range ws.entries {
		if e.Pattern == p {
			return nil
		}
	}
	ws.entries = append(ws.entries, WhitelistEntry{
		Pattern: p,
		Source:  source,
		AddedAt: time.Now(),
	})
	return ws.saveLocked()
}

// Remove deletes a whitelist rule by exact pattern.
func (ws *WhitelistStore) Remove(pattern string) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	next := make([]WhitelistEntry, 0, len(ws.entries))
	changed := false
	for _, e := range ws.entries {
		if e.Pattern == pattern {
			changed = true
			continue
		}
		next = append(next, e)
	}
	if !changed {
		return nil
	}
	ws.entries = next
	return ws.saveLocked()
}

// Matches reports whether absPath is excluded by any user whitelist rule.
func (ws *WhitelistStore) Matches(absPath string) bool {
	if ws == nil {
		return false
	}
	ws.mu.RLock()
	defer ws.mu.RUnlock()

	cleanPath := filepath.Clean(absPath)
	base := filepath.Base(cleanPath)

	for _, e := range ws.entries {
		pat := expandHome(e.Pattern, ws.homeDir)
		cleanPat := filepath.Clean(pat)

		// Exact match or child of whitelisted directory.
		if cleanPath == cleanPat || strings.HasPrefix(cleanPath, cleanPat+string(filepath.Separator)) {
			return true
		}
		// Glob match against full path or basename (for "never clean all named X").
		if ok, _ := filepath.Match(cleanPat, cleanPath); ok {
			return true
		}
		if !strings.Contains(e.Pattern, "/") {
			if ok, _ := filepath.Match(e.Pattern, base); ok {
				return true
			}
		}
	}
	return false
}

func expandHome(p, homeDir string) string {
	if p == "~" {
		return homeDir
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(homeDir, p[2:])
	}
	return p
}
