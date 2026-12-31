package analyzer

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"macos-diskclean/internal/core"
	"macos-diskclean/internal/safety"
)

func createSizedFile(t *testing.T, p string, sz int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(p, make([]byte, sz), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// AC-ANALYZE-01 & AC-ANALYZE-02: size sort, folder notes, top-dir protection, trash & perm-delete inside ~/.Trash
func TestAnalyzerBrowseNotesTrashAndPermDelete(t *testing.T) {
	home := t.TempDir()
	downloads := filepath.Join(home, "Downloads")
	trashDir := filepath.Join(home, ".Trash")
	_ = os.MkdirAll(downloads, 0o755)
	_ = os.MkdirAll(trashDir, 0o755)

	// Create directories with distinct sizes and a known noted folder (~/Library/Caches)
	bigDir := filepath.Join(downloads, "test_large_dir")
	smallDir := filepath.Join(downloads, "small_dir")
	createSizedFile(t, filepath.Join(bigDir, "video.mp4"), 32768)
	createSizedFile(t, filepath.Join(smallDir, "note.txt"), 4096)
	createSizedFile(t, filepath.Join(home, "Library", "Caches", "x.dat"), 8192)

	ws, _ := safety.NewWhitelistStore(home, filepath.Join(home, "wl.json"))
	guard := safety.NewGuard(home, ws, nil)
	eng, err := NewEngine(home, guard)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// Inject sandbox TrashFunc that moves into test home's ~/.Trash
	eng.TrashFunc = func(absPath string) (string, error) {
		dest := filepath.Join(trashDir, filepath.Base(absPath))
		return dest, os.Rename(absPath, dest)
	}

	// 1. Scan home -> verify ~/Library has Chinese note and is marked ProtectedTopDir
	homeSnap, err := eng.ScanDir(context.Background(), home, true, nil)
	if err != nil {
		t.Fatalf("ScanDir(home): %v", err)
	}
	var sawLibraryNote bool
	for _, ent := range homeSnap.Entries {
		if ent.Name == "Library" {
			sawLibraryNote = ent.Note != "" && ent.ProtectedTopDir
		}
	}
	if !sawLibraryNote {
		t.Fatalf("expected ~/Library to carry Chinese folder note and ProtectedTopDir=true")
	}

	// 2. Scan Downloads -> verify descending size order
	dlSnap, err := eng.ScanDir(context.Background(), downloads, true, nil)
	if err != nil {
		t.Fatalf("ScanDir(downloads): %v", err)
	}
	if len(dlSnap.Entries) < 2 || dlSnap.Entries[0].Name != "test_large_dir" {
		t.Fatalf("expected test_large_dir first by descending size, got %+v", dlSnap.Entries)
	}

	// 3. AC-ANALYZE-02 step 1: reject trashing ~/Library
	res, err := eng.TrashItem(filepath.Join(home, "Library"))
	if err == nil || res.Reason != core.ReasonProtectedTopDir {
		t.Fatalf("expected ~/Library trash rejected, got res=%+v err=%v", res, err)
	}

	// 4. AC-ANALYZE-02 step 2: trash ~/Downloads/test_large_dir -> lands in ~/.Trash
	res, err = eng.TrashItem(bigDir)
	if err != nil || res.Status != core.StatusTrashed {
		t.Fatalf("expected bigDir trashed, got res=%+v err=%v", res, err)
	}
	trashedBig := filepath.Join(trashDir, "test_large_dir")
	if _, err := os.Stat(trashedBig); err != nil {
		t.Fatalf("expected bigDir inside ~/.Trash: %v", err)
	}

	// 5. Reject permanent delete outside ~/.Trash
	if _, err := eng.DeletePermanently(smallDir); err == nil {
		t.Fatalf("expected permanent delete outside ~/.Trash to be rejected")
	}

	// 6. AC-ANALYZE-02 step 3: permanent delete inside ~/.Trash succeeds
	eng.Now = time.Now
	delRes, err := eng.DeletePermanently(trashedBig)
	if err != nil || delRes.Status != core.StatusCleaned {
		t.Fatalf("expected permanent delete inside ~/.Trash to succeed, got res=%+v err=%v", delRes, err)
	}
	if _, err := os.Stat(trashedBig); !os.IsNotExist(err) {
		t.Fatalf("expected trashedBig permanently removed")
	}
}
