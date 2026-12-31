package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// AuditRecord captures a completed clean/uninstall/trash batch for troubleshooting.
type AuditRecord struct {
	Timestamp   time.Time    `json:"timestamp"`
	Module      string       `json:"module"`
	TotalFreed  int64        `json:"total_freed_bytes"`
	TotalTrash  int64        `json:"total_trashed_bytes"`
	Cancelled   bool         `json:"cancelled"`
	Results     []ItemResult `json:"results"`
}

// WriteAuditLog appends a JSON record to ~/Library/Logs/macos-diskclean/.
func WriteAuditLog(homeDir string, rec AuditRecord) error {
	if homeDir == "" {
		var err error
		homeDir, err = os.UserHomeDir()
		if err != nil {
			return err
		}
	}
	logDir := filepath.Join(homeDir, "Library", "Logs", "macos-diskclean")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return err
	}
	if rec.Timestamp.IsZero() {
		rec.Timestamp = time.Now()
	}
	name := rec.Timestamp.Format("20060102-150405") + "-" + rec.Module + ".json"
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(logDir, name), data, 0o600)
}
