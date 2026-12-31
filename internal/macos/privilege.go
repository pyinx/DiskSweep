package macos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"macos-diskclean/internal/core"
	"macos-diskclean/internal/safety"
)

// ErrAuthCancelled indicates the user cancelled the macOS administrator authorization prompt.
var ErrAuthCancelled = errors.New("administrator authorization cancelled")

// PrivAction specifies the exact operation permitted inside the privileged subcommand.
type PrivAction string

const (
	PrivActionDelete         PrivAction = "delete"             // Direct remove for system caches (ModeClean)
	PrivActionTrash          PrivAction = "trash"              // Stage & move to invoking user's ~/.Trash (ModeUninstallTrash)
	PrivActionBootoutTrash   PrivAction = "bootout_trash"      // launchctl bootout + move to user's ~/.Trash
	PrivActionDeleteSnapshot PrivAction = "delete_tm_snapshot" // tmutil deletelocalsnapshots <YYYY-MM-DD-HHMMSS>
)

// PrivTask is one item inside a privileged execution manifest.
type PrivTask struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Path    string     `json:"path"`
	Bytes   int64      `json:"bytes"`
	Action  PrivAction `json:"action"`
	MinAge  int        `json:"min_age_days,omitempty"`
	Exts    []string   `json:"file_exts,omitempty"`
}

// PrivManifest is written to a 0600 temp file and executed once by `--priv-exec`.
type PrivManifest struct {
	HomeDir    string     `json:"home_dir"`
	UID        int        `json:"uid"`
	GID        int        `json:"gid"`
	ResultPath string     `json:"result_path"`
	Tasks      []PrivTask `json:"tasks"`
}

// PrivExecutor abstracts privileged execution so tests can inject approval/denial.
type PrivExecutor interface {
	Execute(manifest PrivManifest) ([]core.ItemResult, error)
}

// OSAScriptPrivExecutor runs the current binary with `--priv-exec <manifest>` via one macOS admin prompt.
type OSAScriptPrivExecutor struct {
	SelfBinary string
}

// Execute writes manifest with 0600 permissions, prompts once via osascript, and reads JSON results.
func (e OSAScriptPrivExecutor) Execute(manifest PrivManifest) ([]core.ItemResult, error) {
	if len(manifest.Tasks) == 0 {
		return nil, nil
	}
	bin := e.SelfBinary
	if bin == "" {
		var err error
		bin, err = os.Executable()
		if err != nil {
			return nil, err
		}
	}

	tmpDir, err := os.MkdirTemp("", "diskclean-priv-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	manifestPath := filepath.Join(tmpDir, "manifest.json")
	resultPath := filepath.Join(tmpDir, "result.json")
	manifest.ResultPath = resultPath
	if manifest.UID == 0 {
		manifest.UID = os.Getuid()
		manifest.GID = os.Getgid()
	}

	raw, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(manifestPath, raw, 0o600); err != nil {
		return nil, err
	}

	// Safe single-quoted shell invocation; no user paths ever appear in the shell string.
	shellCmd := fmt.Sprintf("%s --priv-exec %s", shellQuote(bin), shellQuote(manifestPath))
	appleScript := fmt.Sprintf(`do shell script %q with administrator privileges`, shellCmd)
	out, err := exec.Command("osascript", "-e", appleScript).CombinedOutput()
	if err != nil {
		msg := strings.ToLower(string(out))
		if strings.Contains(msg, "user canceled") || strings.Contains(msg, "-128") {
			return nil, ErrAuthCancelled
		}
		return nil, fmt.Errorf("privileged execution failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}

	resRaw, err := os.ReadFile(resultPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read privileged result: %w", err)
	}
	var results []core.ItemResult
	if err := json.Unmarshal(resRaw, &results); err != nil {
		return nil, err
	}
	return results, nil
}

// ExecuteManifest runs inside the `--priv-exec <manifest>` child process.
// It re-validates every path against safety.Guard before performing any filesystem mutation.
func ExecuteManifest(manifestPath string) error {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	var m PrivManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}

	ws, _ := safety.NewWhitelistStore(m.HomeDir, "")
	guard := safety.NewGuard(m.HomeDir, ws, nil)
	results := make([]core.ItemResult, 0, len(m.Tasks))

	for _, task := range m.Tasks {
		res := core.ItemResult{
			ID:         task.ID,
			Name:       task.Name,
			Path:       task.Path,
			Bytes:      task.Bytes,
			FinishedAt: time.Now(),
		}

		// Handle Time Machine local snapshot deletion (strict timestamp validation, no filesystem path).
		if task.Action == PrivActionDeleteSnapshot {
			if !IsValidSnapshotTimestamp(task.Path) {
				res.Status = core.StatusSkipped
				res.Reason = core.ReasonProtected
				res.Detail = "invalid snapshot timestamp"
				results = append(results, res)
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			derr := DeleteLocalTimeMachineSnapshot(ctx, task.Path)
			cancel()
			if derr != nil {
				res.Status = core.StatusFailed
				res.Reason = core.ReasonCommandFailed
				res.Detail = derr.Error()
			} else {
				res.Status = core.StatusCleaned
			}
			results = append(results, res)
			continue
		}

		// Re-validate safety inside the privileged boundary.
		var mode safety.OpMode
		switch task.Action {
		case PrivActionDelete:
			mode = safety.ModeClean
		case PrivActionTrash, PrivActionBootoutTrash:
			mode = safety.ModeUninstallTrash
		default:
			res.Status = core.StatusFailed
			res.Reason = core.ReasonProtected
			results = append(results, res)
			continue
		}

		if reason, verr := guard.Validate(task.Path, mode); verr != nil {
			res.Status = core.StatusSkipped
			res.Reason = reason
			res.Detail = verr.Error()
			results = append(results, res)
			continue
		}

		if _, serr := os.Lstat(task.Path); errors.Is(serr, os.ErrNotExist) {
			res.Status = core.StatusSkipped
			res.Reason = core.ReasonMissing
			results = append(results, res)
			continue
		}

		switch task.Action {
		case PrivActionDelete:
			if task.MinAge > 0 || len(task.Exts) > 0 {
				freed, derr := deleteFilteredFiles(task.Path, task.MinAge, task.Exts)
				if derr != nil {
					res.Status = core.StatusFailed
					res.Reason = core.ReasonCommandFailed
					res.Detail = derr.Error()
				} else {
					res.Status = core.StatusCleaned
					res.Bytes = freed
				}
			} else {
				if derr := os.RemoveAll(task.Path); derr != nil {
					res.Status = core.StatusFailed
					res.Reason = core.ReasonPermission
					res.Detail = derr.Error()
				} else {
					res.Status = core.StatusCleaned
				}
			}

		case PrivActionTrash, PrivActionBootoutTrash:
			if task.Action == PrivActionBootoutTrash {
				BootoutLaunchPlist(task.Path, true)
			}
			dest, terr := stagedMoveToUserTrash(task.Path, m.HomeDir, m.UID, m.GID)
			if terr != nil {
				res.Status = core.StatusFailed
				res.Reason = core.ReasonPermission
				res.Detail = terr.Error()
			} else {
				res.Status = core.StatusTrashed
				res.TrashPath = dest
			}
		}

		results = append(results, res)
	}

	out, err := json.Marshal(results)
	if err != nil {
		return err
	}
	if err := os.WriteFile(m.ResultPath, out, 0o600); err != nil {
		return err
	}
	if m.UID > 0 {
		_ = os.Chown(m.ResultPath, m.UID, m.GID)
	}
	return nil
}

// stagedMoveToUserTrash mirrors Mole.app's safe no-clobber/no-follow Trash move for root-owned items:
// move to a staging dir first, resolve a non-colliding destination in ~/.Trash, move & chown, rollback on failure.
func stagedMoveToUserTrash(srcPath, homeDir string, uid, gid int) (string, error) {
	cleanSrc := filepath.Clean(srcPath)
	trashDir := filepath.Join(filepath.Clean(homeDir), ".Trash")
	if err := os.MkdirAll(trashDir, 0o700); err != nil {
		return "", err
	}

	base := filepath.Base(cleanSrc)
	dest := filepath.Join(trashDir, base)
	if _, err := os.Lstat(dest); err == nil {
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		for i := 1; i <= 999; i++ {
			cand := filepath.Join(trashDir, fmt.Sprintf("%s %d%s", stem, i, ext))
			if _, serr := os.Lstat(cand); errors.Is(serr, os.ErrNotExist) {
				dest = cand
				break
			}
		}
	}

	// Use /bin/mv -h -n (no-follow, no-clobber) matching Mole's contract.
	cmd := exec.Command("/bin/mv", "-h", "-n", cleanSrc, dest)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("mv to trash failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	// Verify source actually moved (BSD mv -n exits 0 even on collision).
	if _, err := os.Lstat(cleanSrc); err == nil {
		return "", fmt.Errorf("trash destination occupied, source still present: %s", cleanSrc)
	}
	if uid > 0 {
		_ = chownRecursive(dest, uid, gid)
	}
	return dest, nil
}

func chownRecursive(root string, uid, gid int) error {
	return filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		_ = os.Lchown(p, uid, gid)
		return nil
	})
}

func deleteFilteredFiles(root string, minAgeDays int, exts []string) (int64, error) {
	cutoff := time.Now().AddDate(0, 0, -minAgeDays)
	extSet := make(map[string]bool, len(exts))
	for _, e := range exts {
		extSet[strings.ToLower(e)] = true
	}
	var freed int64
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if len(extSet) > 0 && !extSet[strings.ToLower(filepath.Ext(p))] {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		if minAgeDays > 0 && info.ModTime().After(cutoff) {
			return nil
		}
		sz := PhysicalSize(info, nil)
		if rerr := os.Remove(p); rerr == nil {
			freed += sz
		}
		return nil
	})
	return freed, err
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
