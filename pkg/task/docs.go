package task

import (
	"os"
	"path/filepath"
)

// Documents returns the file names of the task's documents which exist, in the order
// they're shown: the main document, details.md, and pr-explanation.md. The main document is
// review.md for a review of pr-review, and the design document (<dir>.md, or README.md in
// old tasks) for the other tasks. taskDir is the task's directory.
func Documents(taskDir string, t *Task) []string {
	main := []string{t.Dir + ".md", "README.md"}
	if t.Type == TypePRReview {
		main = []string{"review.md"}
	}
	candidates := [][]string{
		main,
		{"details.md"},
		{"pr-explanation.md"},
	}
	files := make([]string, 0, len(candidates))
	for _, names := range candidates {
		for _, name := range names {
			if isFile(filepath.Join(taskDir, name)) {
				files = append(files, name)
				break
			}
		}
	}
	return files
}

// IsMainDocument reports whether name, one of the names Documents returns, is the task's
// main document rather than details.md or pr-explanation.md.
func IsMainDocument(name string) bool {
	return name != "details.md" && name != "pr-explanation.md"
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}
