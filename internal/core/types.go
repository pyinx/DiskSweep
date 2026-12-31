package core

import (
	"fmt"
	"math"
	"time"
)

// SafetyLevel defines the risk classification of a cleanable item.
type SafetyLevel string

const (
	SafetySafe    SafetyLevel = "safe"    // Default selected: regenerable caches/logs
	SafetyReview  SafetyLevel = "review"  // Default unselected: expensive dev/AI caches, orphans, trash
	SafetyManual  SafetyLevel = "manual"  // Display only: never auto-deleted (e.g. iOS backups, Ollama)
	SafetyBlocked SafetyLevel = "blocked" // Hard-protected or whitelisted: excluded from clean list
)

// ActionStatus represents the final outcome of a single cleanup/uninstall item.
type ActionStatus string

const (
	StatusCleaned ActionStatus = "cleaned"
	StatusTrashed ActionStatus = "trashed"
	StatusSkipped ActionStatus = "skipped"
	StatusFailed  ActionStatus = "failed"
)

// SkipOrFailReason provides machine-readable and user-facing explanations.
type SkipOrFailReason string

const (
	ReasonNone                SkipOrFailReason = ""
	ReasonRunning             SkipOrFailReason = "关联应用仍在运行"
	ReasonWhitelisted         SkipOrFailReason = "已由白名单保留"
	ReasonProtected           SkipOrFailReason = "内置规则保护此位置"
	ReasonMissing             SkipOrFailReason = "未找到可处理的内容"
	ReasonPermission          SkipOrFailReason = "当前账户无权操作"
	ReasonNeedsFDA            SkipOrFailReason = "请开启完全磁盘访问"
	ReasonAdminRequired       SkipOrFailReason = "此项需管理员批准，请授权后重试"
	ReasonAdminCancelled      SkipOrFailReason = "授权已取消，此项未处理"
	ReasonCommandTimeout      SkipOrFailReason = "外部命令执行超时，建议手动运行"
	ReasonCommandFailed       SkipOrFailReason = "执行清理命令失败"
	ReasonCancelled           SkipOrFailReason = "用户已取消"
	ReasonProtectedTopDir     SkipOrFailReason = "受保护的系统或个人顶层目录，不可删除"
	ReasonUninstallAborted    SkipOrFailReason = "应用本体需要管理员授权，已中止本次卸载以保留完整状态"
)

// DiskUsage holds macOS Finder / System Settings consistent volume metrics.
type DiskUsage struct {
	VolumeName     string `json:"volume_name"`
	MountPath      string `json:"mount_path"`
	TotalBytes     uint64 `json:"total_bytes"`
	AvailableBytes uint64 `json:"available_bytes"` // Important usage capacity (consistent with Finder/System Settings)
	UsedBytes      uint64 `json:"used_bytes"`
	PurgeableBytes uint64 `json:"purgeable_bytes"`
}

// ItemResult records the execution result of a single path or command.
type ItemResult struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	Path       string           `json:"path"`
	Bytes      int64            `json:"bytes"`
	Status     ActionStatus     `json:"status"`
	Reason     SkipOrFailReason `json:"reason,omitempty"`
	Detail     string           `json:"detail,omitempty"`
	TrashPath  string           `json:"trash_path,omitempty"`
	FinishedAt time.Time        `json:"finished_at"`
}

// FormatBytes formats bytes using macOS Finder decimal units (1 KB = 1000 B), 1 decimal place.
func FormatBytes(b int64) string {
	if b <= 0 {
		return "0 B"
	}
	if b < 1000 {
		return fmt.Sprintf("%d B", b)
	}
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	val := float64(b)
	idx := -1
	for val >= 1000 && idx < len(units)-1 {
		val /= 1000
		idx++
	}
	// Round to 1 decimal place cleanly.
	rounded := math.Round(val*10) / 10
	return fmt.Sprintf("%.1f %s", rounded, units[idx])
}

// FormatUintBytes is a convenience wrapper for uint64 sizes.
func FormatUintBytes(b uint64) string {
	if b > math.MaxInt64 {
		return FormatBytes(math.MaxInt64)
	}
	return FormatBytes(int64(b))
}

// FormatRelativeTime formats a last-used timestamp in concise Chinese matching PRD specs.
func FormatRelativeTime(t time.Time, now time.Time) string {
	if t.IsZero() {
		return "从未使用"
	}
	diff := now.Sub(t)
	if diff < 0 {
		return "今天"
	}
	days := int(diff.Hours() / 24)
	switch {
	case days == 0:
		return "今天"
	case days < 30:
		return fmt.Sprintf("%d 天前", days)
	case days < 365:
		months := days / 30
		if months < 1 {
			months = 1
		}
		return fmt.Sprintf("%d 个月前", months)
	default:
		return "超过一年未用"
	}
}
