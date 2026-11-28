package persist

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIdenticalSettingsKeepTheirInodeAndModificationTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	data := []byte(`{"volume":42}`)
	if err := WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Unix(100, 0)
	if err := os.Chtimes(path, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(path)
	if err := WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(path)
	if !os.SameFile(before, after) || !after.ModTime().Equal(oldTime) {
		t.Fatal("identical settings caused a persistent write")
	}
}

func TestChangedSettingsReplaceAtomicallyAndKeepPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "settings.json")
	if err := WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	old, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if err := WriteFile(path, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	current, _ := os.ReadFile(path)
	previous, _ := io.ReadAll(old)
	info, _ := os.Stat(path)
	if string(current) != "new" || string(previous) != "old" || info.Mode().Perm() != 0600 {
		t.Fatalf("atomic save failed: current=%q old=%q mode=%v", current, previous, info.Mode())
	}
}

func TestSameContentsRepairIncorrectPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(path, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("settings permissions were not repaired")
	}
}

func TestFailedSaveLeavesExistingDestinationAndNoTemporaryFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "settings.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "keep"), []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(path, []byte("new"), 0600); err == nil {
		t.Fatal("replaced a non-file destination")
	}
	children, _ := os.ReadDir(root)
	if len(children) != 1 || children[0].Name() != "settings.json" {
		t.Fatal("failed save leaked a temporary file")
	}
	saved, _ := os.ReadFile(filepath.Join(path, "keep"))
	if string(saved) != "untouched" {
		t.Fatal("failed save damaged existing state")
	}
}

func TestIdenticalTargetBehindSymlinkIsReplacedRatherThanFollowed(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "other")
	path := filepath.Join(root, "settings.json")
	if err := os.WriteFile(target, []byte("same"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(path, []byte("same"), 0600); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Lstat(path)
	if !info.Mode().IsRegular() {
		t.Fatal("preserved a symlink as the settings destination")
	}
}
