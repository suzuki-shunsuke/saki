package bookmark_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/bookmark"
)

func TestLocate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		env     map[string]string
		want    string
		wantErr bool
	}{
		{name: "SAKI_BOOKMARKS", env: map[string]string{"SAKI_BOOKMARKS": "/a/b.yaml", "XDG_DATA_HOME": "/x", "HOME": "/h"}, want: "/a/b.yaml"},
		{name: "XDG_DATA_HOME", env: map[string]string{"XDG_DATA_HOME": "/x", "HOME": "/h"}, want: filepath.Join("/x", "saki", "bookmarks.yaml")},
		{name: "HOME", env: map[string]string{"HOME": "/h"}, want: filepath.Join("/h", ".local", "share", "saki", "bookmarks.yaml")},
		{name: "none", env: map[string]string{}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := bookmark.Locate(func(k string) string { return tt.env[k] })
			if tt.wantErr {
				if !errors.Is(err, bookmark.ErrNoPath) {
					t.Fatalf("error = %v, want ErrNoPath", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func ids(s *bookmark.Snapshot) []string {
	list := make([]string, 0, len(s.IDs))
	for id := range s.IDs {
		list = append(list, id)
	}
	sort.Strings(list)
	return list
}

func mkdir(t *testing.T, p string) string {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStore(t *testing.T) { //nolint:cyclop,funlen // one scenario
	t.Parallel()
	root := t.TempDir()
	tasksA := mkdir(t, filepath.Join(root, "a", "tasks"))
	tasksB := mkdir(t, filepath.Join(root, "b", "tasks"))
	path := filepath.Join(root, "data", "saki", "bookmarks.yaml")
	s := bookmark.NewStore(path)

	// A missing file has no bookmark.
	snap, err := s.Load(tasksA)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.IDs) != 0 || snap.Digest != "none" {
		t.Fatalf("missing file: ids %v, digest %q", ids(snap), snap.Digest)
	}

	// The first bookmark creates the directory and the file.
	if _, err := s.Set(tasksA, "x", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set(tasksA, "y", true); err != nil {
		t.Fatal(err)
	}
	snap, err = s.Set(tasksB, "x", true)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"x"}, ids(snap)); diff != "" {
		t.Errorf("b (-want +got):\n%s", diff)
	}
	// The relative path of the same directory has the same bookmarks.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(wd, tasksA)
	if err != nil {
		t.Fatal(err)
	}
	snap, err = s.Load(rel)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"x", "y"}, ids(snap)); diff != "" {
		t.Errorf("a (-want +got):\n%s", diff)
	}
	if !snap.Has("x") || snap.Has("z") {
		t.Errorf("Has: x %v, z %v", snap.Has("x"), snap.Has("z"))
	}

	// Setting the same state again doesn't change the file.
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set(tasksA, "x", true); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("the file changed:\n%s\n%s", before, after)
	}

	// Removing the last bookmark of a tasks directory removes the directory from the file.
	if _, err := s.Set(tasksB, "x", false); err != nil {
		t.Fatal(err)
	}
	snap, err = s.Set(tasksA, "x", false)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"y"}, ids(snap)); diff != "" {
		t.Errorf("a after removal (-want +got):\n%s", diff)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	realA, err := filepath.EvalSymlinks(tasksA)
	if err != nil {
		t.Fatal(err)
	}
	want := "tasks_dirs:\n  " + realA + ":\n  - \"y\"\n"
	if string(b) != want {
		t.Errorf("file:\n%s\nwant:\n%s", b, want)
	}
	if snap.Digest == "none" || snap.Digest == "" {
		t.Errorf("digest %q", snap.Digest)
	}
}

func TestStoreBrokenFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tasksDir := mkdir(t, filepath.Join(root, "tasks"))
	path := filepath.Join(root, "bookmarks.yaml")
	broken := "tasks_dirs: [\n"
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	s := bookmark.NewStore(path)
	if _, err := s.Load(tasksDir); err == nil {
		t.Error("Load: no error")
	}
	if _, err := s.Set(tasksDir, "x", true); err == nil {
		t.Error("Set: no error")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != broken {
		t.Errorf("the broken file was overwritten: %q", b)
	}
}

func TestStoreSymlink(t *testing.T) { //nolint:cyclop // one scenario
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need a privilege on Windows")
	}
	root := t.TempDir()
	tasksDir := mkdir(t, filepath.Join(root, "tasks"))
	// The tasks directory through a link has the same bookmarks.
	linkedTasks := filepath.Join(root, "linked-tasks")
	if err := os.Symlink(tasksDir, linkedTasks); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(mkdir(t, filepath.Join(root, "dotfiles")), "bookmarks.yaml")
	// A mode other than the default, to check that it's kept.
	if err := os.WriteFile(target, nil, 0o640); err != nil { //nolint:gosec
		t.Fatal(err)
	}
	link := filepath.Join(root, "bookmarks.yaml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	s := bookmark.NewStore(link)
	if _, err := s.Set(linkedTasks, "x", true); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced with a file")
	}
	realInfo, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if realInfo.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, want 0640", realInfo.Mode().Perm())
	}
	snap, err := s.Load(tasksDir)
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Has("x") {
		t.Error("the bookmark through the link isn't found")
	}
}

func TestStoreConcurrent(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	tasksDir := mkdir(t, filepath.Join(root, "tasks"))
	s := bookmark.NewStore(filepath.Join(root, "bookmarks.yaml"))
	names := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	var wg sync.WaitGroup
	for _, n := range names {
		wg.Go(func() {
			if _, err := s.Set(tasksDir, n, true); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	snap, err := s.Load(tasksDir)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(names, ids(snap)); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

func TestSnapshotNil(t *testing.T) {
	t.Parallel()
	var s *bookmark.Snapshot
	if s.Has("x") {
		t.Error("a nil snapshot has a bookmark")
	}
}

func TestStoreDanglingSymlink(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need a privilege on Windows")
	}
	root := t.TempDir()
	tasksDir := mkdir(t, filepath.Join(root, "tasks"))
	// The link points to a file to be created, relative to the link's directory.
	mkdir(t, filepath.Join(root, "dotfiles"))
	link := filepath.Join(root, "bookmarks.yaml")
	if err := os.Symlink(filepath.Join("dotfiles", "bookmarks.yaml"), link); err != nil {
		t.Fatal(err)
	}
	s := bookmark.NewStore(link)
	if _, err := s.Set(tasksDir, "x", true); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced with a file")
	}
	if _, err := os.Stat(filepath.Join(root, "dotfiles", "bookmarks.yaml")); err != nil {
		t.Errorf("the file the link points to wasn't created: %v", err)
	}
}

func TestStoreWriteError(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the mode of a directory doesn't stop writing on Windows")
	}
	root := t.TempDir()
	tasksDir := mkdir(t, filepath.Join(root, "tasks"))
	dir := mkdir(t, filepath.Join(root, "ro"))
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	_, err := bookmark.NewStore(filepath.Join(dir, "bookmarks.yaml")).Set(tasksDir, "x", true)
	if !errors.Is(err, bookmark.ErrWrite) {
		t.Errorf("error = %v, want ErrWrite", err)
	}
}
