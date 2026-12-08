package tool

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// StageFile prepares a synced replacement beside abs without changing the destination.
// The caller must rename or remove the returned temporary file.
func (r Root) StageFile(abs string, data []byte, mode os.FileMode) (string, error) {
	f, err := r.CreateTemp(filepath.Dir(abs), ".hint-tmp-")
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode.Perm())
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return "", fmt.Errorf("stage replacement: %w", errors.Join(err, r.Remove(f.Name())))
	}
	return f.Name(), nil
}
