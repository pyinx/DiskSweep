package macos

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestQueryDiskUsageAndWorkspaceApps(t *testing.T) {
	usage, err := QueryDiskUsage("/")
	if err != nil {
		t.Fatalf("QueryDiskUsage failed: %v", err)
	}
	if usage.TotalBytes == 0 || usage.AvailableBytes == 0 {
		t.Fatalf("unexpected zero disk usage: %+v", usage)
	}
	t.Logf("Disk usage: volume=%s total=%d avail=%d used=%d purgeable=%d",
		usage.VolumeName, usage.TotalBytes, usage.AvailableBytes, usage.UsedBytes, usage.PurgeableBytes)

	names, bundles := RunningWorkspaceApps()
	if len(names) == 0 && len(bundles) == 0 {
		t.Fatalf("expected at least one running macOS workspace app")
	}
	t.Logf("Detected %d running workspace app names, %d bundle IDs", len(names), len(bundles))
}

func TestMoveToTrashRealNSFileManager(t *testing.T) {
	tmpDir := t.TempDir()
	probe := filepath.Join(tmpDir, "diskclean-trash-probe.txt")
	if err := os.WriteFile(probe, []byte("probe"), 0o644); err != nil {
		t.Fatalf("write probe: %v", err)
	}

	trashPath, err := MoveToTrash(probe)
	if err != nil {
		t.Fatalf("MoveToTrash failed: %v", err)
	}
	defer func() {
		if trashPath != "" {
			_ = os.Remove(trashPath)
		}
	}()

	if _, err := os.Stat(probe); !os.IsNotExist(err) {
		t.Fatalf("expected original probe removed after MoveToTrash")
	}
	if trashPath == "" {
		t.Fatalf("expected non-empty resulting trash path")
	}
	if _, err := os.Stat(trashPath); err != nil {
		t.Fatalf("expected probe inside macOS Trash at %s: %v", trashPath, err)
	}
	t.Logf("NSFileManager moved probe to Trash: %s (cleaned up in defer)", trashPath)
}

func TestConcurrentObjCAutoreleasePoolStability(t *testing.T) {
	// Regression test for SIGSEGV in AutoreleasePoolPage::pop when Go migrates
	// goroutines across OS threads during concurrent Objective-C calls.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 15; j++ {
				if u, err := QueryDiskUsage("/"); err != nil || u.TotalBytes == 0 {
					t.Errorf("QueryDiskUsage failed: err=%v u=%+v", err, u)
					return
				}
				names, bundles := RunningWorkspaceApps()
				if len(names) == 0 && len(bundles) == 0 {
					t.Errorf("RunningWorkspaceApps returned empty")
					return
				}
			}
		}()
	}
	wg.Wait()
}
