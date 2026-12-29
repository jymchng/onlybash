package disk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// deletedPrefix names a folder that is being deleted: a kill in between leaves
// one, which the next start deletes.
const deletedPrefix = ".deleted-"

// RemoveFolder deletes dir and all that is in it. From its first step on the
// folder is not there under its name, also when the process ends halfway.
func RemoveFolder(dir string) error {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	gone := filepath.Join(filepath.Dir(dir), deletedPrefix+filepath.Base(dir))
	if err := os.RemoveAll(gone); err != nil {
		return os.RemoveAll(dir)
	}
	if err := Rename(dir, gone); err != nil {
		return os.RemoveAll(dir) // Windows, while a file in it is open
	}
	return os.RemoveAll(gone)
}

// HalfRemoved are the names of the folders in parent whose deletion was cut short.
func HalfRemoved(parent string) (names []string) {
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		if name, ok := strings.CutPrefix(e.Name(), deletedPrefix); ok && name != "" {
			names = append(names, name)
		}
	}
	return names
}

// FinishRemoving deletes what is left of the folder name of HalfRemoved.
func FinishRemoving(parent, name string) error {
	return os.RemoveAll(filepath.Join(parent, deletedPrefix+name))
}
