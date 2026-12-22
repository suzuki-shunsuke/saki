package task

import (
	"regexp"
	"slices"
	"strings"
)

// The search query is used by saki task search and by the search box of saki serve, which
// searches on the server with pkg/controller/tasksearch.

// Query is a parsed search query.
type Query struct {
	// Words are the terms that aren't field conditions, each looked for in the name, the
	// description, and, for saki task search, the documents.
	Words []*Word
	// Conditions are the field conditions "<key>:<values>" and "-<key>:<values>".
	Conditions []*Condition
}

// Word is a term of a query that isn't a field condition.
type Word struct {
	// Text is the lowercase term.
	Text string
	// Ref is <owner>/<repo>#<number> when the term is the URL of a GitHub pull request or
	// issue, and empty otherwise.
	Ref string
	// Repo is <owner>/<repo> when the term is the URL of another page in a GitHub repository,
	// and empty otherwise.
	Repo string
}

// Condition is a field condition of a query.
type Condition struct {
	// Key is one of FieldKeys.
	Key string
	// Exclude is true for "-<key>:<values>", which keeps the tasks having none of the values.
	Exclude bool
	// Values are the lowercase values, none of them empty. A value ending with "*" matches the
	// field values starting with the value without that one "*" (see Fields.Match).
	Values []string
}

// FieldKeys are the keys of the field conditions "<key>:<values>".
var FieldKeys = []string{"type", "status", "assignee", KeyParent, "tag", "repo", "issue", "pr", KeyBookmark} //nolint:gochecknoglobals

// KeyBookmark is the key of the field condition on whether the task is bookmarked. Its value
// is "true" or "false". It isn't in task.yaml: the bookmarks are kept in a file of the person
// (see pkg/bookmark), so the caller of SearchFields sets it with SetBookmark.
const KeyBookmark = "bookmark"

var (
	// queryGitHubRefPattern matches the URL of a GitHub pull request or issue, optionally
	// followed by a path, a query, or a fragment (.../pull/1/files, .../pull/1#issuecomment-2).
	queryGitHubRefPattern = regexp.MustCompile(`^https://github\.com/([^/?#]+)/([^/?#]+)/(?:pull|issues)/([0-9]+)(?:[/?#].*)?$`)
	// queryGitHubRepoPattern matches the URL of any page in a GitHub repository.
	queryGitHubRepoPattern = regexp.MustCompile(`^https://github\.com/([^/?#]+)/([^/?#]+)(?:[/?#].*)?$`)
)

// ParseQuery parses a search query. The query is split by spaces (see IsSpace) into
// lowercase terms. "<key>:a,b" keeps tasks whose field has a or b, and "-<key>:a,b" keeps
// tasks whose field has neither. A value ending with "*" matches by prefix, so
// "status:human-*" keeps tasks whose status starts with "human-". Only the first character
// is taken as "-", and everything after the first ":" is the value, so URLs work. Empty
// values are dropped, and a condition without values is ignored. Any other term, including
// "-word" without a known key, is a word.
func ParseQuery(query string) *Query {
	q := &Query{}
	for _, t := range strings.FieldsFunc(strings.ToLower(query), IsSpace) {
		body, exclude := strings.CutPrefix(t, "-")
		key, value, found := strings.Cut(body, ":")
		if !found || !slices.Contains(FieldKeys, key) {
			q.Words = append(q.Words, newWord(t))
			continue
		}
		values := slices.DeleteFunc(strings.Split(value, ","), func(v string) bool { return v == "" })
		if len(values) > 0 {
			q.Conditions = append(q.Conditions, &Condition{Key: key, Exclude: exclude, Values: values})
		}
	}
	return q
}

func newWord(t string) *Word {
	w := &Word{Text: t}
	if m := queryGitHubRefPattern.FindStringSubmatch(t); m != nil {
		w.Ref = m[1] + "/" + m[2] + "#" + m[3]
		return w
	}
	if m := queryGitHubRepoPattern.FindStringSubmatch(t); m != nil {
		w.Repo = m[1] + "/" + m[2]
	}
	return w
}

// HasCondition reports whether the query has a field condition of the key.
func (q *Query) HasCondition(key string) bool {
	return slices.ContainsFunc(q.Conditions, func(c *Condition) bool { return c.Key == key })
}

// IsEmpty reports whether the query has neither a word nor a field condition, so that it
// matches every task.
func (q *Query) IsEmpty() bool {
	return len(q.Words) == 0 && len(q.Conditions) == 0
}

// Fields are the lowercase values each field key of a query matches for a task.
type Fields map[string]map[string]struct{}

// exactOnlySuffix is added to a field key to hold the values the key matches only when a
// condition value is equal to them, not by prefix. parent has the task's own id there, so
// that parent:foo finds foo with its children while parent:* finds only the tasks with a
// parent.
const exactOnlySuffix = "\x00exact"

// Has reports whether the field key has the lowercase value v.
func (f Fields) Has(key, v string) bool {
	_, ok := f[key][v]
	return ok
}

// SearchFields returns the values each field key matches for t, lowercase. type and status
// are one value (none if empty). bookmark isn't set: see SetBookmark.
func SearchFields(t *Task) Fields {
	set := func(values ...string) map[string]struct{} {
		m := make(map[string]struct{}, len(values))
		for _, v := range values {
			if v != "" {
				m[strings.ToLower(v)] = struct{}{}
			}
		}
		return m
	}
	return Fields{
		"type":                      set(t.Type),
		"status":                    set(t.Status),
		"assignee":                  set(t.Assignees...),
		KeyParent:                   set(t.Parent),
		KeyParent + exactOnlySuffix: set(t.Dir),
		"tag":                       set(t.Tags...),
		"repo":                      set(SearchURLs(t.Repositories)...),
		"issue":                     set(SearchURLs(t.Issues)...),
		"pr":                        set(SearchURLs(t.PullRequests)...),
	}
}

// SetBookmark sets the value of the bookmark field: "true" when the task is bookmarked, and
// "false" otherwise.
func (f Fields) SetBookmark(bookmarked bool) {
	v := "false"
	if bookmarked {
		v = "true"
	}
	f[KeyBookmark] = map[string]struct{}{v: {}}
}

// Match reports whether the field key has a value matching the lowercase condition value v.
// A v ending with "*" matches the values starting with v without that one "*", so "*" alone
// matches any value. Any other v matches the value equal to it, including the values the key
// matches only exactly (parent matches the task's own id this way).
func (f Fields) Match(key, v string) bool {
	prefix, ok := strings.CutSuffix(v, "*")
	if !ok {
		return f.Has(key, v) || f.Has(key+exactOnlySuffix, v)
	}
	for value := range f[key] {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

// MatchConditions reports whether fields meet every field condition of the query: each
// condition has a value matching the field (see Fields.Match), and each exclusion has none.
func (q *Query) MatchConditions(fields Fields) bool {
	for _, c := range q.Conditions {
		has := slices.ContainsFunc(c.Values, func(v string) bool { return fields.Match(c.Key, v) })
		if has == c.Exclude {
			return false
		}
	}
	return true
}

// MatchURL reports whether the word is the URL of a pull request or issue that the task has
// in its pull_requests or issues, or the URL of another page in a repository the task has in
// its repositories.
func (w *Word) MatchURL(fields Fields) bool {
	if w.Ref != "" {
		return fields.Has("pr", w.Ref) || fields.Has("issue", w.Ref)
	}
	return w.Repo != "" && fields.Has("repo", w.Repo)
}
