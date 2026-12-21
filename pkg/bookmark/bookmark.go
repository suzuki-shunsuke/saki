// Package bookmark reads and writes the bookmarks of the tasks.
//
// The bookmarks belong to a person rather than a repository, so they're in a file in the
// person's home directory: $SAKI_BOOKMARKS, else $XDG_DATA_HOME/saki/bookmarks.yaml, else
// ~/.local/share/saki/bookmarks.yaml. The file is separate from the configuration file
// because saki rewrites it, while a person writes the configuration file.
//
// The file keeps the bookmarks per tasks directory, keyed by the directory's absolute path
// with the symbolic links resolved, so that tasks with the same id in different tasks
// directories don't share a bookmark.
package bookmark

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/goccy/go-yaml"
)

const (
	// fileMode is the mode of a new bookmark file: only the person reads it.
	fileMode fs.FileMode = 0o600
	dirMode  fs.FileMode = 0o755
)

// ErrWrite is wrapped by the errors of Set which failed to write the file, rather than to
// read it.
var ErrWrite = errors.New("write the bookmark file")

// ErrNoPath is returned by Locate when no environment variable tells where the file is.
var ErrNoPath = errors.New("neither SAKI_BOOKMARKS, XDG_DATA_HOME nor HOME is set")

// Locate returns the path of the bookmark file, reading the environment variables with
// getenv.
func Locate(getenv func(string) string) (string, error) {
	if p := getenv("SAKI_BOOKMARKS"); p != "" {
		return p, nil
	}
	if d := getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "saki", "bookmarks.yaml"), nil
	}
	if d := getenv("HOME"); d != "" {
		return filepath.Join(d, ".local", "share", "saki", "bookmarks.yaml"), nil
	}
	return "", ErrNoPath
}

// file is the content of the bookmark file.
type file struct {
	// TasksDirs maps the absolute path of a tasks directory to the ids of its bookmarked
	// tasks, in the order they were bookmarked.
	TasksDirs map[string][]string `yaml:"tasks_dirs"`
}

// Snapshot is the bookmarks of a tasks directory read from the file at once.
type Snapshot struct {
	// IDs are the ids of the bookmarked tasks. It may have ids of tasks which no longer
	// exist: they're kept in the file in case the tasks come back.
	IDs map[string]struct{}
	// Digest changes when the content of the file changes, so that a change of the
	// bookmarks can be noticed. It's "none" when the file doesn't exist.
	Digest string
}

// Has reports whether the task id is bookmarked. A nil Snapshot has no bookmark.
func (s *Snapshot) Has(id string) bool {
	if s == nil {
		return false
	}
	_, ok := s.IDs[id]
	return ok
}

// Store reads and writes the bookmark file at a path. Set is serialized, so that
// concurrent changes in a process don't lose each other. Changes made by other processes
// at the same time may be lost.
type Store struct {
	path string
	mu   sync.Mutex
}

// NewStore returns a Store of the bookmark file at path.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// Path returns the path of the bookmark file.
func (s *Store) Path() string {
	return s.path
}

// Load reads the bookmarks of tasksDir. A missing file has no bookmark.
func (s *Store) Load(tasksDir string) (*Snapshot, error) {
	key, err := normalizeDir(tasksDir)
	if err != nil {
		return nil, err
	}
	f, digest, err := s.read()
	if err != nil {
		return nil, err
	}
	return snapshot(f, key, digest), nil
}

// Set bookmarks the task id of tasksDir, or removes its bookmark when bookmarked is false,
// and returns the bookmarks after the change. The file isn't written when it can't be read,
// so that a broken file is left for the person to fix. A tasks directory without bookmarks
// is removed from the file.
func (s *Store) Set(tasksDir, id string, bookmarked bool) (*Snapshot, error) {
	key, err := normalizeDir(tasksDir)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, digest, err := s.read()
	if err != nil {
		return nil, err
	}
	ids := f.TasksDirs[key]
	has := slices.Contains(ids, id)
	if has == bookmarked {
		return snapshot(f, key, digest), nil
	}
	if bookmarked {
		ids = append(ids, id)
	} else {
		ids = slices.DeleteFunc(ids, func(v string) bool { return v == id })
	}
	if f.TasksDirs == nil {
		f.TasksDirs = map[string][]string{}
	}
	if len(ids) == 0 {
		delete(f.TasksDirs, key)
	} else {
		f.TasksDirs[key] = ids
	}
	b, err := yaml.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("encode the bookmarks: %w", err)
	}
	if err := writeFile(s.path, b); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrWrite, err)
	}
	return snapshot(f, key, digestOf(b)), nil
}

// read reads the file and returns its content and digest.
func (s *Store) read() (*file, string, error) {
	b, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &file{}, "none", nil
		}
		return nil, "", fmt.Errorf("read the bookmark file: %w", err)
	}
	f := &file{}
	if err := yaml.Unmarshal(b, f); err != nil {
		return nil, "", fmt.Errorf("parse the bookmark file %s: %w", s.path, err)
	}
	return f, digestOf(b), nil
}

func snapshot(f *file, key, digest string) *Snapshot {
	ids := f.TasksDirs[key]
	m := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		m[id] = struct{}{}
	}
	return &Snapshot{IDs: m, Digest: digest}
}

func digestOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// normalizeDir returns the absolute path of the tasks directory with the symbolic links
// resolved, the key of the file.
func normalizeDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("get the absolute path of the tasks directory %s: %w", dir, err)
	}
	p, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve the tasks directory %s: %w", dir, err)
	}
	return p, nil
}

// writeFile replaces the file at p with b, so that a reader never sees a half-written
// file. When p is a symbolic link, the file it points to is replaced, and the link is
// kept. The mode of an existing file is kept.
func writeFile(p string, b []byte) error {
	target, err := resolveLinks(p)
	if err != nil {
		return err
	}
	mode := fileMode
	if info, err := os.Stat(target); err == nil {
		mode = info.Mode().Perm()
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("create the directory of the bookmark file: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".bookmarks-*.yaml")
	if err != nil {
		return fmt.Errorf("create a temporary file for the bookmark file: %w", err)
	}
	tmpName := tmp.Name()
	// The temporary file is removed unless it was renamed.
	defer os.Remove(tmpName)
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write the bookmark file: %w", err)
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set the mode of the bookmark file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write the bookmark file: %w", err)
	}
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("replace the bookmark file: %w", err)
	}
	return nil
}

// maxLinks is the most symbolic links resolveLinks follows, so that a loop of links ends.
const maxLinks = 40

// resolveLinks follows the symbolic links of the file at p, and returns the path of the file
// they point to, which may not exist yet: a link to a file to be created, e.g. in a
// repository of dotfiles, is kept rather than replaced with the file.
func resolveLinks(p string) (string, error) {
	for range maxLinks {
		info, err := os.Lstat(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return p, nil
			}
			return "", fmt.Errorf("get the information of the bookmark file: %w", err)
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return p, nil
		}
		dest, err := os.Readlink(p)
		if err != nil {
			return "", fmt.Errorf("read the link of the bookmark file: %w", err)
		}
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(filepath.Dir(p), dest)
		}
		p = dest
	}
	return "", fmt.Errorf("too many links to the bookmark file: %s", p)
}
