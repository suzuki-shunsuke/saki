package task

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

// Fingerprint returns a value which changes when the tasks Read returns may have changed:
// when a directory directly under dir is added, removed, or renamed, or when a file counted
// in a task's UpdatedAt is added, removed, or changes its size or modification time.
// It only lists the directories and reads the information of the files, without reading
// their contents, so that it's cheap enough to be called every few seconds.
// A file whose contents change without changing its size or modification time isn't noticed.
// Files directly under dir are ignored, as Read ignores them.
func Fingerprint(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read the tasks directory: %w", err)
	}
	h := sha256.New()
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		// The directory name is written even if the directory has no file, so that adding or
		// removing an empty directory changes the fingerprint too.
		writeField(h, "d", entry.Name())
		writeFiles(h, filepath.Join(dir, entry.Name()), entry.Name())
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// writeFiles writes the path, the size, and the modification time of the files under
// taskDir counted in UpdatedAt. name is the task's directory name, which the paths are
// written relative to.
func writeFiles(h hash.Hash, taskDir, name string) {
	_ = filepath.WalkDir(taskDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return walkDirAction(path, taskDir, d, err)
		}
		info, ok := countedFile(d)
		if !ok {
			return nil
		}
		rel, err := filepath.Rel(taskDir, path)
		if err != nil {
			return nil //nolint:nilerr // a file whose path can't be made relative is skipped
		}
		writeField(h, "f", filepath.Join(name, rel),
			strconv.FormatInt(info.Size(), 10),
			strconv.FormatInt(info.ModTime().UnixNano(), 10))
		return nil
	})
}

// writeField writes a record of values to h. The values are separated by NUL and the
// record ends with a newline, so that different records can't be written the same.
func writeField(h hash.Hash, kind string, values ...string) {
	_, _ = h.Write([]byte(kind))
	for _, v := range values {
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(v))
	}
	_, _ = h.Write([]byte{'\n'})
}
