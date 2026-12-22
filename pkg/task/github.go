package task

import "regexp"

// githubRefPattern matches the URL of a GitHub repository, issue, or pull request, with at
// most one trailing slash.
var githubRefPattern = regexp.MustCompile(`^https://github\.com/([^/?#]+)/([^/?#]+)(?:/(?:issues|pull)/([0-9]+))?/?$`)

// ShortGitHubRef returns <owner>/<repo> for the URL of a GitHub repository and
// <owner>/<repo>#<number> for the URL of an issue or a pull request, and false for any other
// URL. Only the form of the URL is checked, so it doesn't matter which key the URL is in.
func ShortGitHubRef(url string) (string, bool) {
	m := githubRefPattern.FindStringSubmatch(url)
	if m == nil {
		return "", false
	}
	ref := m[1] + "/" + m[2]
	if m[3] != "" {
		ref += "#" + m[3]
	}
	return ref, true
}

// SearchURLs returns the values repo:, issue:, and pr: of a search query match for urls:
// each URL as written in task.yaml and, if the URL has one, its short form (see
// ShortGitHubRef).
func SearchURLs(urls []string) []string {
	values := make([]string, 0, 2*len(urls)) //nolint:mnd
	for _, u := range urls {
		values = append(values, u)
		if ref, ok := ShortGitHubRef(u); ok {
			values = append(values, ref)
		}
	}
	return values
}
