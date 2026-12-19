package task_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// fingerprintTasks creates a tasks directory whose files all have the same modification
// time, so that a change is detected only by what the test changes.
func fingerprintTasks(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, p := range []string{
		filepath.Join("a", "task.yaml"),
		filepath.Join("a", "details.md"),
		filepath.Join("a", "sub", "note.md"),
		filepath.Join("b", "task.yaml"),
	} {
		path := filepath.Join(dir, p)
		writeFile(t, path, "status: todo\n")
		setMtime(t, path, base)
	}
	return dir
}

func fingerprint(t *testing.T, dir string) string {
	t.Helper()
	fp, err := task.Fingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	return fp
}

func TestFingerprint(t *testing.T) { //nolint:funlen // one table of changes
	t.Parallel()
	tests := []struct {
		name string
		// change changes the tasks directory created by fingerprintTasks.
		change  func(t *testing.T, dir string)
		changed bool
	}{
		{
			name:    "nothing changes",
			change:  func(*testing.T, string) {},
			changed: false,
		},
		{
			name: "task.yaml's size changes",
			change: func(t *testing.T, dir string) {
				t.Helper()
				path := filepath.Join(dir, "a", "task.yaml")
				writeFile(t, path, "status: doing\n")
				setMtime(t, path, base)
			},
			changed: true,
		},
		{
			name: "task.yaml's modification time changes",
			change: func(t *testing.T, dir string) {
				t.Helper()
				setMtime(t, filepath.Join(dir, "a", "task.yaml"), base.Add(1))
			},
			changed: true,
		},
		{
			name: "a document changes",
			change: func(t *testing.T, dir string) {
				t.Helper()
				setMtime(t, filepath.Join(dir, "a", "details.md"), base.Add(1))
			},
			changed: true,
		},
		{
			name: "a file in a subdirectory changes",
			change: func(t *testing.T, dir string) {
				t.Helper()
				setMtime(t, filepath.Join(dir, "a", "sub", "note.md"), base.Add(1))
			},
			changed: true,
		},
		{
			name: "a file is added",
			change: func(t *testing.T, dir string) {
				t.Helper()
				path := filepath.Join(dir, "b", "details.md")
				writeFile(t, path, "")
				setMtime(t, path, base)
			},
			changed: true,
		},
		{
			name: "a task is added",
			change: func(t *testing.T, dir string) {
				t.Helper()
				path := filepath.Join(dir, "c", "task.yaml")
				writeFile(t, path, "status: todo\n")
				setMtime(t, path, base)
			},
			changed: true,
		},
		{
			name: "an empty directory is added",
			change: func(t *testing.T, dir string) {
				t.Helper()
				if err := os.Mkdir(filepath.Join(dir, "c"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			changed: true,
		},
		{
			name: "a task is removed",
			change: func(t *testing.T, dir string) {
				t.Helper()
				if err := os.RemoveAll(filepath.Join(dir, "b")); err != nil {
					t.Fatal(err)
				}
			},
			changed: true,
		},
		{
			name: "a task is renamed",
			change: func(t *testing.T, dir string) {
				t.Helper()
				if err := os.Rename(filepath.Join(dir, "b"), filepath.Join(dir, "c")); err != nil {
					t.Fatal(err)
				}
			},
			changed: true,
		},
		{
			name: "a hidden file changes",
			change: func(t *testing.T, dir string) {
				t.Helper()
				writeFile(t, filepath.Join(dir, "a", ".task.yaml.swp"), "x")
			},
			changed: false,
		},
		{
			name: "a backup file changes",
			change: func(t *testing.T, dir string) {
				t.Helper()
				writeFile(t, filepath.Join(dir, "a", "task.yaml~"), "x")
			},
			changed: false,
		},
		{
			name: "a file in a hidden directory changes",
			change: func(t *testing.T, dir string) {
				t.Helper()
				writeFile(t, filepath.Join(dir, "a", ".cache", "x"), "x")
			},
			changed: false,
		},
		{
			name: "a file directly under the tasks directory changes",
			change: func(t *testing.T, dir string) {
				t.Helper()
				writeFile(t, filepath.Join(dir, "README.md"), "x")
			},
			changed: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := fingerprintTasks(t)
			before := fingerprint(t, dir)
			tt.change(t, dir)
			after := fingerprint(t, dir)
			if got := before != after; got != tt.changed {
				t.Errorf("changed = %v, want %v", got, tt.changed)
			}
		})
	}
}

func TestFingerprintNoDir(t *testing.T) {
	t.Parallel()
	if _, err := task.Fingerprint(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("want an error")
	}
}
