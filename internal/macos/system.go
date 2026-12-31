package macos

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ProcessDetector implements safety.ProcessInspector combining NSWorkspace + ps CLI tools,
// with a short TTL snapshot cache so parallel rule scans don't spawn hundreds of ps/ObjC calls.
type ProcessDetector struct {
	mu      sync.Mutex
	names   map[string]bool
	bundles map[string]bool
	at      time.Time
}

// NewProcessDetector creates a cached macOS process detector.
func NewProcessDetector() *ProcessDetector {
	return &ProcessDetector{}
}

// Invalidate forces the next inspection to capture a fresh live snapshot (used right before deletion).
func (p *ProcessDetector) Invalidate() {
	p.mu.Lock()
	p.at = time.Time{}
	p.mu.Unlock()
}

func (p *ProcessDetector) snapshot() (map[string]bool, map[string]bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.at.IsZero() && time.Since(p.at) < 2*time.Second {
		return p.names, p.bundles
	}
	names, bundles := RunningWorkspaceApps()
	out, err := exec.Command("ps", "-axo", "comm=").Output()
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			base := strings.ToLower(filepath.Base(line))
			names[base] = true
		}
	}
	p.names = names
	p.bundles = bundles
	p.at = time.Now()
	return p.names, p.bundles
}

// RunningNames returns lowercased names of running GUI apps and CLI build tools.
func (p *ProcessDetector) RunningNames() map[string]bool {
	names, _ := p.snapshot()
	return names
}

// RunningBundleIDs returns lowercased bundle IDs of running macOS GUI apps.
func (p *ProcessDetector) RunningBundleIDs() map[string]bool {
	_, bundles := p.snapshot()
	return bundles
}

// HasFullDiskAccess checks readability of macOS TCC-protected directories.
func HasFullDiskAccess(homeDir string) bool {
	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}
	probes := []string{
		filepath.Join(homeDir, "Library", "Safari"),
		filepath.Join(homeDir, "Library", "Mail"),
		"/Library/Application Support/com.apple.TCC/TCC.db",
	}
	for _, p := range probes {
		f, err := os.Open(p)
		if err == nil {
			_ = f.Close()
			return true
		}
	}
	return false
}

// OpenFullDiskAccessSettings opens macOS System Settings › Privacy & Security › Full Disk Access.
func OpenFullDiskAccessSettings() error {
	return exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles").Run()
}

// RevealInFinder highlights absPath in Finder.
func RevealInFinder(absPath string) error {
	return exec.Command("open", "-R", absPath).Run()
}

// OpenInFinder opens a folder or file in Finder.
func OpenInFinder(absPath string) error {
	return exec.Command("open", absPath).Run()
}

// QueryLastUsedTime reads Spotlight kMDItemLastUsedDate and falls back to file mtime.
func QueryLastUsedTime(appPath string) time.Time {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "mdls", "-name", "kMDItemLastUsedDate", "-raw", appPath).Output()
	if err == nil {
		raw := strings.TrimSpace(string(out))
		if raw != "" && raw != "(null)" {
			if t, perr := time.Parse("2006-01-02 15:04:05 -0700", raw); perr == nil {
				return t
			}
		}
	}
	if info, err := os.Stat(appPath); err == nil {
		return info.ModTime()
	}
	return time.Time{}
}

// QuitAppGracefully attempts to quit a running application cleanly and waits up to timeout (default 5s).
func QuitAppGracefully(bundleID, appPath string, timeout time.Duration) (bool, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	if bundleID != "" {
		script := fmt.Sprintf(`tell application id %q to quit`, bundleID)
		_ = exec.Command("osascript", "-e", script).Run()
	}
	if appPath != "" {
		_ = exec.Command("pkill", "-TERM", "-f", appPath).Run()
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !IsAppRunning(bundleID, appPath) {
			return true, nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return !IsAppRunning(bundleID, appPath), nil
}

// ForceQuitApp sends SIGKILL to processes matching appPath.
func ForceQuitApp(bundleID, appPath string) error {
	if appPath != "" {
		_ = exec.Command("pkill", "-KILL", "-f", appPath).Run()
	}
	time.Sleep(300 * time.Millisecond)
	if IsAppRunning(bundleID, appPath) {
		return errors.New("进程未能强制退出")
	}
	return nil
}

// IsAppRunning reports whether the app bundle or executable path is currently running.
func IsAppRunning(bundleID, appPath string) bool {
	if bundleID != "" {
		_, bundles := RunningWorkspaceApps()
		if bundles[strings.ToLower(bundleID)] {
			return true
		}
	}
	if appPath != "" {
		err := exec.Command("pgrep", "-f", appPath).Run()
		if err == nil {
			return true
		}
	}
	return false
}

// BootoutLaunchPlist stops and unloads a LaunchAgent/LaunchDaemon before moving it to Trash.
func BootoutLaunchPlist(plistPath string, isSystem bool) {
	label := strings.TrimSuffix(filepath.Base(plistPath), ".plist")
	if isSystem {
		_ = exec.Command("/bin/launchctl", "bootout", "system/"+label).Run()
		_ = exec.Command("/bin/launchctl", "bootout", "system", plistPath).Run()
	} else {
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		_ = exec.Command("/bin/launchctl", "bootout", domain+"/"+label).Run()
		_ = exec.Command("/bin/launchctl", "bootout", domain, plistPath).Run()
	}
}

// RenderAppIconPNG extracts and caches a 64x64 PNG icon for a macOS .app bundle using sips.
func RenderAppIconPNG(appPath, iconFile, cacheDir string) ([]byte, error) {
	if iconFile == "" {
		return nil, os.ErrNotExist
	}
	if !strings.HasSuffix(strings.ToLower(iconFile), ".icns") {
		iconFile += ".icns"
	}
	icnsPath := filepath.Join(appPath, "Contents", "Resources", iconFile)
	if _, err := os.Stat(icnsPath); err != nil {
		return nil, err
	}
	if cacheDir == "" {
		cacheDir = filepath.Join(os.TempDir(), "macos-diskclean-icons")
	}
	_ = os.MkdirAll(cacheDir, 0o755)
	outName := strings.ReplaceAll(filepath.Base(appPath), " ", "_") + ".png"
	outPath := filepath.Join(cacheDir, outName)
	if data, err := os.ReadFile(outPath); err == nil && len(data) > 0 {
		return data, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "sips", "-s", "format", "png", "-Z", "64", icnsPath, "--out", outPath).Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(outPath)
}

// PhysicalSize returns actual physical disk blocks allocated (st_blocks * 512) for a file info,
// deduplicating hard links via dev/ino when seen map is provided.
func PhysicalSize(info os.FileInfo, seen map[FileKey]struct{}) int64 {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return info.Size()
	}
	if seen != nil && st.Nlink > 1 && !info.IsDir() {
		key := FileKey{Dev: st.Dev, Ino: st.Ino}
		if _, dup := seen[key]; dup {
			return 0
		}
		seen[key] = struct{}{}
	}
	if st.Blocks > 0 {
		return st.Blocks * 512
	}
	return 0
}

// FileKey uniquely identifies an inode on a device for hard-link deduplication.
type FileKey struct {
	Dev int32
	Ino uint64
}

// AccessTime returns macOS st_atimespec for orphan 60-day inactivity checks.
func AccessTime(info os.FileInfo) time.Time {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Atimespec.Sec, st.Atimespec.Nsec)
	}
	return info.ModTime()
}

// RunCommandWithTimeout runs a CLI cleanup command (e.g. brew cleanup) with a hard timeout.
func RunCommandWithTimeout(ctx context.Context, timeout time.Duration, args []string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("empty command")
	}
	if _, err := exec.LookPath(args[0]); err != nil {
		return "", err
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, args[0], args[1:]...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	if cctx.Err() == context.DeadlineExceeded {
		return buf.String(), context.DeadlineExceeded
	}
	return buf.String(), err
}
