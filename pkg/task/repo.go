package task

import (
	"regexp"
	"strings"
	"unicode"
)

// pullRequestURLPattern matches the URL of a GitHub pull request, optionally followed by a
// path, a query, or a fragment. The owner and the repository are limited to the characters
// GitHub allows, because pr-review writes to tasks/review_<owner>_<repo>_<number>/. (?i) isn't
// used: its Unicode case folding would let non-ASCII characters such as "ſ" through.
var pullRequestURLPattern = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+)/([A-Za-z0-9._-]+)/pull/([0-9]+)(?:[/?#].*)?$`)

// repositoryURLPattern matches the URL of a GitHub repository, as written in repositories of
// task.yaml, optionally followed by ".git" and "/".
var repositoryURLPattern = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+)/([A-Za-z0-9._-]+?)(?:\.git)?/?$`)

// IsSpace reports whether r is a space for the browser or for Go: JavaScript's trim and \s
// count U+FEFF but not U+0085, and unicode.IsSpace the other way round. The browser's check
// of saki serve uses the same set, so that its button and the server agree.
func IsSpace(r rune) bool {
	return unicode.IsSpace(r) || r == '\uFEFF'
}

// ParsePullRequestURL returns the owner, the repository, and the number of text when it is
// the URL of one pull request, with only spaces around it. Any Unicode space inside rejects
// it, as the browser's check of saki serve does (RE2's \s is ASCII only).
func ParsePullRequestURL(text string) (string, string, string, bool) {
	s := strings.TrimFunc(text, IsSpace)
	if strings.ContainsFunc(s, IsSpace) {
		return "", "", "", false
	}
	m := pullRequestURLPattern.FindStringSubmatch(s)
	if m == nil || !validRepoName(m[2]) {
		return "", "", "", false
	}
	return m[1], m[2], m[3], true
}

// ParseRepositoryURL returns the owner and the repository of the URL of a GitHub repository,
// https://github.com/<owner>/<repo>, ignoring a trailing ".git" and "/".
func ParseRepositoryURL(u string) (string, string, bool) {
	m := repositoryURLPattern.FindStringSubmatch(u)
	if m == nil || !validRepoName(m[2]) {
		return "", "", false
	}
	return m[1], m[2], true
}

func validRepoName(name string) bool {
	return name != "." && name != ".."
}

// Repo returns the owner and the repository the task is about, and false when it has none.
// A review of pr-review is about the repository of the first URL of a pull request in
// pull_requests, the one its tab is named after. Otherwise, and for a review without one, it
// is the first of repositories, when that is the URL of a GitHub repository.
func (t *Task) Repo() (string, string, bool) {
	if t.Type == TypePRReview {
		for _, u := range t.PullRequests {
			if owner, repo, _, ok := ParsePullRequestURL(u); ok {
				return owner, repo, true
			}
		}
	}
	if len(t.Repositories) == 0 {
		return "", "", false
	}
	return ParseRepositoryURL(strings.TrimSpace(t.Repositories[0]))
}
