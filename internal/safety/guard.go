package safety

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"macos-diskclean/internal/core"
)

// OpMode determines which safety invariants apply to a target path.
type OpMode string

const (
	ModeClean           OpMode = "clean"            // Direct delete for known junk rules
	ModeAnalyzeTrash    OpMode = "analyze_trash"    // Move to Trash from Disk Analyzer
	ModeAnalyzePermDel  OpMode = "analyze_perm_del" // Permanent delete inside ~/.Trash only
	ModeUninstallTrash  OpMode = "uninstall_trash"  // Move app & leftovers to Trash
)

// ProcessInspector abstracts running process checks for testability.
type ProcessInspector interface {
	RunningNames() map[string]bool
	RunningBundleIDs() map[string]bool
}

// Guard is the single authoritative safety validator used by all modules and privileged executors.
type Guard struct {
	HomeDir   string
	Whitelist *WhitelistStore
	Processes ProcessInspector
}

// HardProtectedSummary exposes read-only descriptions of built-in protections for Settings UI.
type HardProtectedSummary struct {
	Title       string
	Description string
	Examples    string
}

// BuiltinProtectionSummaries returns transparent read-only summary items for the Settings view.
func BuiltinProtectionSummaries() []HardProtectedSummary {
	return []HardProtectedSummary{
		{
			Title:       "系统关键组件与输入法",
			Description: "保护 macOS 核心服务、钥匙串、蓝牙与网络配置、系统及第三方输入法",
			Examples:    "com.apple.* 核心项、Keychains、HIToolbox / InputSource / KeyLayout",
		},
		{
			Title:       "密码管理器与安全工具",
			Description: "禁止清理主流密码管理器与硬件密钥管理数据",
			Examples:    "1Password、Bitwarden、LastPass、Dashlane、KeePassXC、Authy、YubiKey",
		},
		{
			Title:       "网络代理工具配置",
			Description: "硬编码跳过代理工具配置与运行目录，避免断网或丢失订阅规则",
			Examples:    "Clash / ClashX、Surge、mihomo",
		},
		{
			Title:       "高风险登录会话与签名归档",
			Description: "常规缓存清理自动跳过登录态存储与已签名发布归档",
			Examples:    "~/Library/HTTPStorages、~/Library/Developer/Xcode/Archives、Mail 索引",
		},
		{
			Title:       "聊天软件核心数据库与个人文档",
			Description: "硬保护微信、钉钉聊天记录数据库与账号存储，仅允许在确认后清理媒体与资源缓存",
			Examples:    "xwechat_files/*/db_storage、DingTalkMac/*/DBFiles、UserStorage",
		},
		{
			Title:       "系统与个人顶层目录防误删",
			Description: "空间分析禁止删除系统顶层目录及个人标准顶层文件夹本身（允许清理其内部子项）",
			Examples:    "/、/Applications、/Library、/System、~/、~/Desktop、~/Documents、~/Library",
		},
	}
}

// Hard-protected bundle patterns (aligned with Mole's SYSTEM_CRITICAL_BUNDLES + DATA_PROTECTED_BUNDLES).
var hardProtectedBundlePatterns = []string{
	"com.apple.*",
	"loginwindow",
	"dock",
	"systempreferences",
	"finder",
	"safari",
	"keychain*",
	"security*",
	"bluetooth*",
	"wifi*",
	"network*",
	"tcc",
	"notification*",
	"accessibility*",
	"universalaccess*",
	"hitoolbox*",
	"textinput*",
	"keyboard*",
	"inputsource*",
	"keylayout*",
	"globalpreferences",
	".globalpreferences",
	// Password managers & security
	"com.1password.*",
	"com.agilebits.*",
	"com.lastpass.*",
	"com.dashlane.*",
	"com.bitwarden.*",
	"com.keepassx.*",
	"org.keepassx.*",
	"com.authy.*",
	"com.yubico.*",
}

// Major vendor prefixes protected from automatic orphan cleanup.
var orphanProtectedVendors = []string{
	"com.apple.",
	"com.adobe.",
	"com.microsoft.",
	"com.google.",
	"org.mozilla.",
	"com.jetbrains.",
	"com.docker.",
}

// Substrings hard-blocked in Clean mode (never disabled by user).
var hardBlockedCleanSubstrings = []string{
	"clash",
	"surge",
	"mihomo",
	"1password",
	"agilebits",
	"bitwarden",
	"keepass",
	"com.apple.launchservices",
	"com.apple.bird",
	"com.apple.metadata",
	"/db_storage",
	"/dbfiles",
	"/userstorage",
	"/commonstorage",
	"/userkms",
}

// NewGuard creates a safety guard anchored at homeDir.
func NewGuard(homeDir string, ws *WhitelistStore, proc ProcessInspector) *Guard {
	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}
	return &Guard{
		HomeDir:   filepath.Clean(homeDir),
		Whitelist: ws,
		Processes: proc,
	}
}

// IsProtectedBundle reports whether bundleID belongs to system critical or protected security apps.
func (g *Guard) IsProtectedBundle(bundleID string) bool {
	low := strings.ToLower(strings.TrimSpace(bundleID))
	if low == "" {
		return false
	}
	for _, pat := range hardProtectedBundlePatterns {
		if ok, _ := filepath.Match(pat, low); ok {
			return true
		}
		if strings.HasSuffix(pat, "*") && strings.HasPrefix(low, strings.TrimSuffix(pat, "*")) {
			return true
		}
	}
	return false
}

// IsOrphanProtected reports whether bundleID should be excluded from orphan app cleanup.
func (g *Guard) IsOrphanProtected(bundleID string) bool {
	if g.IsProtectedBundle(bundleID) {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(bundleID))
	for _, prefix := range orphanProtectedVendors {
		if strings.HasPrefix(low, prefix) {
			return true
		}
	}
	return false
}

// IsSystemApp reports whether an application path or bundle ID is a macOS built-in system app.
func (g *Guard) IsSystemApp(appPath, bundleID string) bool {
	clean := filepath.Clean(appPath)
	if strings.HasPrefix(clean, "/System/") || strings.HasPrefix(clean, "/System/Applications") {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(bundleID))
	if strings.HasPrefix(low, "com.apple.") {
		// Allow uninstalling optional third-party/user Apple apps in /Applications?
		// Per PRD AC-UNINSTALL-03, macOS built-in apps like Safari/Calculator/Finder are shielded.
		return true
	}
	return false
}

// IsProtectedTopDir reports whether absPath is a system top directory, volume root,
// user home directory, or standard macOS personal top-level directory that must never be deleted itself.
func (g *Guard) IsProtectedTopDir(absPath string) bool {
	clean := filepath.Clean(absPath)

	// System top dirs
	sysProtected := map[string]bool{
		"/":                     true,
		"/Applications":         true,
		"/Library":              true,
		"/System":               true,
		"/Users":                true,
		"/Volumes":              true,
		"/bin":                  true,
		"/sbin":                 true,
		"/usr":                  true,
		"/etc":                  true,
		"/var":                  true,
		"/private":              true,
		"/private/var":          true,
		"/private/etc":          true,
		"/tmp":                  true,
		"/private/tmp":          true,
		"/opt":                  true,
		"/dev":                  true,
	}
	if sysProtected[clean] {
		return true
	}

	// Direct mounted volume root: /Volumes/<VolumeName>
	if strings.HasPrefix(clean, "/Volumes/") {
		rel := strings.TrimPrefix(clean, "/Volumes/")
		if !strings.Contains(rel, "/") {
			return true
		}
	}

	// User home & standard personal top-level directories
	if g.HomeDir != "" {
		home := filepath.Clean(g.HomeDir)
		personalTop := []string{
			home,
			filepath.Join(home, "Desktop"),
			filepath.Join(home, "Documents"),
			filepath.Join(home, "Downloads"),
			filepath.Join(home, "Library"),
			filepath.Join(home, "Movies"),
			filepath.Join(home, "Music"),
			filepath.Join(home, "Pictures"),
			filepath.Join(home, "Public"),
			filepath.Join(home, ".Trash"),
			filepath.Join(home, ".ssh"),
		}
		for _, p := range personalTop {
			if clean == p {
				return true
			}
		}
	}
	return false
}

// IsHardBlockedCleanPath reports whether absPath hits non-overridable safety blocks in Clean mode.
func (g *Guard) IsHardBlockedCleanPath(absPath string) bool {
	clean := filepath.Clean(absPath)
	if g.IsProtectedTopDir(clean) {
		return true
	}
	// Never clean inside /System or Keychains or Xcode Archives or SSH
	if strings.HasPrefix(clean, "/System/") {
		return true
	}
	home := filepath.Clean(g.HomeDir)
	protectedPrefixes := []string{
		filepath.Join(home, "Library", "Keychains"),
		filepath.Join(home, "Library", "Developer", "Xcode", "Archives"),
		filepath.Join(home, ".ssh"),
	}
	for _, p := range protectedPrefixes {
		if clean == p || strings.HasPrefix(clean, p+string(filepath.Separator)) {
			return true
		}
	}
	// Protect non-orphan ~/Library/HTTPStorages direct cleanup (handled specifically by orphan rule only if >60d)
	low := strings.ToLower(clean)
	for _, sub := range hardBlockedCleanSubstrings {
		if strings.Contains(low, sub) {
			return true
		}
	}
	return false
}

// IsInsideUserTrash reports whether absPath is strictly inside ~/.Trash (not ~/.Trash itself).
func (g *Guard) IsInsideUserTrash(absPath string) bool {
	clean := filepath.Clean(absPath)
	trashRoot := filepath.Join(filepath.Clean(g.HomeDir), ".Trash")
	return strings.HasPrefix(clean, trashRoot+string(filepath.Separator))
}

// Validate checks all safety invariants for absPath under mode, including symlink escape prevention.
func (g *Guard) Validate(absPath string, mode OpMode) (core.SkipOrFailReason, error) {
	if strings.TrimSpace(absPath) == "" || !filepath.IsAbs(absPath) {
		return core.ReasonProtected, fmt.Errorf("path must be absolute: %q", absPath)
	}
	clean := filepath.Clean(absPath)

	// Symlink escape check: evaluate parent realpath; if target itself is a symlink, do not follow into protected dirs.
	if info, err := os.Lstat(clean); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			if resolved, rerr := filepath.EvalSymlinks(clean); rerr == nil {
				if g.IsProtectedTopDir(resolved) || strings.HasPrefix(resolved, "/System/") {
					return core.ReasonProtected, fmt.Errorf("symlink points to protected target: %s -> %s", clean, resolved)
				}
			}
		} else {
			if resolved, rerr := filepath.EvalSymlinks(clean); rerr == nil {
				// On macOS /tmp -> /private/tmp, /var -> /private/var are normal; still verify top dirs.
				if g.IsProtectedTopDir(resolved) && clean != filepath.Join(g.HomeDir, ".Trash") {
					return core.ReasonProtectedTopDir, fmt.Errorf("protected top-level directory: %s", clean)
				}
			}
		}
	}

	switch mode {
	case ModeClean:
		if g.IsHardBlockedCleanPath(clean) {
			return core.ReasonProtected, fmt.Errorf("hard-protected path: %s", clean)
		}
		if g.Whitelist != nil && g.Whitelist.Matches(clean) {
			return core.ReasonWhitelisted, fmt.Errorf("whitelisted path: %s", clean)
		}
	case ModeAnalyzeTrash:
		if g.IsProtectedTopDir(clean) {
			return core.ReasonProtectedTopDir, fmt.Errorf("cannot trash top-level directory: %s", clean)
		}
	case ModeAnalyzePermDel:
		if !g.IsInsideUserTrash(clean) {
			return core.ReasonProtected, fmt.Errorf("permanent delete in analyzer allowed only inside ~/.Trash: %s", clean)
		}
	case ModeUninstallTrash:
		if g.IsProtectedTopDir(clean) || strings.HasPrefix(clean, "/System/") {
			return core.ReasonProtected, fmt.Errorf("protected system path cannot be uninstalled: %s", clean)
		}
	default:
		return core.ReasonProtected, fmt.Errorf("unknown safety mode: %s", mode)
	}
	return core.ReasonNone, nil
}

// IsAnyOwnerRunning checks whether any of the named processes or bundle IDs is currently active.
func (g *Guard) IsAnyOwnerRunning(owners []string) (string, bool) {
	if g.Processes == nil || len(owners) == 0 {
		return "", false
	}
	names := g.Processes.RunningNames()
	bundles := g.Processes.RunningBundleIDs()
	for _, owner := range owners {
		low := strings.ToLower(strings.TrimSpace(owner))
		if low == "" {
			continue
		}
		if names[low] || bundles[low] {
			return owner, true
		}
	}
	return "", false
}
