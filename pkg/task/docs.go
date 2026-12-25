package task

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// MainDocument is the file name of the main document of a task of any type, which a human
// reads first.
const MainDocument = "README.md"

// documentNames returns the names of the documents every task may have, in the order they're
// shown.
func documentNames() []string {
	return []string{MainDocument, "details.md", "pr-explanation.md"}
}

// IsDocumentName reports whether name is one of the names of the documents every task may
// have. The PR Explanations named after their pull requests aren't among them.
func IsDocumentName(name string) bool {
	return slices.Contains(documentNames(), name)
}

// numberedExplanations matches the PR Explanations of a task with two or more pull requests,
// pr-explanation-<owner>-<repo>-<number>.md.
const numberedExplanations = "pr-explanation-*.md"

// Documents returns the file names of the task's documents which exist, in the order
// they're shown: the main document, details.md, pr-explanation.md, and then the PR
// Explanations named after their pull requests, in the order of their names. taskDir is the
// task's directory.
func Documents(taskDir string) []string {
	names := documentNames()
	files := make([]string, 0, len(names))
	for _, name := range names {
		if isFile(filepath.Join(taskDir, name)) {
			files = append(files, name)
		}
	}
	// The directory is read rather than globbed, because its path may have the characters of
	// a pattern. The entries are sorted by their names.
	entries, err := os.ReadDir(taskDir)
	if err != nil {
		return files
	}
	for _, e := range entries {
		if ok, _ := path.Match(numberedExplanations, e.Name()); ok && isFile(filepath.Join(taskDir, e.Name())) {
			files = append(files, e.Name())
		}
	}
	return files
}

// AllDocuments returns every Markdown and HTML file under the task's directory taskDir, as
// paths relative to it separated by slashes: the documents Documents returns first, and then
// the others in the order of their paths. The others are among the files Fingerprint counts,
// so that adding or removing one changes the fingerprint.
func AllDocuments(taskDir string) []string {
	files := Documents(taskDir)
	known := make([]fs.FileInfo, 0, len(files))
	for _, name := range files {
		// A symbolic link isn't followed, so that the file it points to is listed too.
		if info, err := os.Lstat(filepath.Join(taskDir, name)); err == nil {
			known = append(known, info)
		}
	}
	others := []string{}
	_ = filepath.WalkDir(taskDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return walkDirAction(p, taskDir, d, err)
		}
		if !IsMarkdown(p) && !IsHTML(p) {
			return nil
		}
		info, ok := countedFile(d)
		if !ok {
			return nil
		}
		// The files are compared rather than their names, because Documents returns README.md
		// for Readme.md on a case-insensitive file system.
		if slices.ContainsFunc(known, func(k fs.FileInfo) bool { return os.SameFile(k, info) }) {
			return nil
		}
		rel, err := filepath.Rel(taskDir, p)
		if err != nil {
			return nil //nolint:nilerr // a file whose path can't be made relative is skipped
		}
		others = append(others, filepath.ToSlash(rel))
		return nil
	})
	slices.Sort(others)
	return append(files, others...)
}

// IsMarkdown reports whether name is the name of a Markdown file.
func IsMarkdown(name string) bool {
	return hasExt(name, ".md", ".markdown")
}

// IsHTML reports whether name is the name of an HTML file.
func IsHTML(name string) bool {
	return hasExt(name, ".html", ".htm")
}

func hasExt(name string, exts ...string) bool {
	return slices.Contains(exts, strings.ToLower(path.Ext(filepath.ToSlash(name))))
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}
