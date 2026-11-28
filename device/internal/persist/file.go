// Package persist saves small durable settings without rewriting identical files.
package persist

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// WriteFile replaces a settings file atomically only when its bytes or mode
// changed. Changed settings are synced before publication, then the directory
// entry is synced too; they do not share the diagnostic log's flush timer.
// Callers retain their existing locks around read/modify/save operations.
func WriteFile(path string, data []byte, mode os.FileMode) error {
	info, err := os.Lstat(path)
	if err == nil && info.Mode().IsRegular() && info.Size() == int64(len(data)) && info.Mode().Perm() == mode.Perm() {
		previous, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("read settings: %w", readErr)
		}
		if bytes.Equal(previous, data) {
			return nil
		}
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("inspect settings: %w", err)
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	if err = file.Chmod(mode); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(temporary, path); err != nil {
		return err
	}
	parent, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.Sync()
}
