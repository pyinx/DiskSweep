package macos

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// LocalSnapshot represents a macOS APFS Time Machine local snapshot on /.
type LocalSnapshot struct {
	FullName  string // e.g. com.apple.TimeMachine.2026-12-29-143012.local
	Timestamp string // e.g. 2026-12-29-143012
}

var tmSnapshotRe = regexp.MustCompile(`^com\.apple\.TimeMachine\.(\d{4}-\d{2}-\d{2}-\d{6})\.local$`)
var tmTimestampRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-\d{6}$`)

// IsValidSnapshotTimestamp validates strict YYYY-MM-DD-HHMMSS format before invoking tmutil.
func IsValidSnapshotTimestamp(ts string) bool {
	return tmTimestampRe.MatchString(strings.TrimSpace(ts))
}

// ParseLocalSnapshotsOutput parses stdout of `tmutil listlocalsnapshots /`.
func ParseLocalSnapshotsOutput(out string) []LocalSnapshot {
	var snaps []LocalSnapshot
	seen := make(map[string]bool)
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		m := tmSnapshotRe.FindStringSubmatch(trimmed)
		if len(m) != 2 {
			continue
		}
		ts := m[1]
		if seen[ts] {
			continue
		}
		seen[ts] = true
		snaps = append(snaps, LocalSnapshot{
			FullName:  trimmed,
			Timestamp: ts,
		})
	}
	return snaps
}

// ListLocalTimeMachineSnapshots queries APFS Time Machine local snapshots on /.
func ListLocalTimeMachineSnapshots(ctx context.Context) ([]LocalSnapshot, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/tmutil", "listlocalsnapshots", "/")
	out, err := cmd.CombinedOutput()
	if err != nil {
		// tmutil may exit non-zero on restricted environments; parse any lines if present.
		snaps := ParseLocalSnapshotsOutput(string(out))
		if len(snaps) > 0 {
			return snaps, nil
		}
		return nil, fmt.Errorf("tmutil listlocalsnapshots: %w", err)
	}
	return ParseLocalSnapshotsOutput(string(out)), nil
}

// DeleteLocalTimeMachineSnapshot deletes one local Time Machine snapshot by strict timestamp.
func DeleteLocalTimeMachineSnapshot(ctx context.Context, timestamp string) error {
	ts := strings.TrimSpace(timestamp)
	if !IsValidSnapshotTimestamp(ts) {
		return fmt.Errorf("invalid Time Machine snapshot timestamp: %q", ts)
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/tmutil", "deletelocalsnapshots", ts)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("tmutil deletelocalsnapshots %s: %v (%s)", ts, err, strings.TrimSpace(string(out)))
	}
	return nil
}
