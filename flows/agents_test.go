package flows_test

import (
	"path"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/google/go-cmp/cmp"
)

// TestDevFlow_agents checks that the definitions of the agents of dev-flow can be saved as they
// are as agents of Claude Code, and that the instructions on reviews of dev-flow
// and pr-review tell to use them.
func TestDevFlow_agents(t *testing.T) {
	t.Parallel()
	docs := flowDocs(t, devFlow)
	prReviewSteps := flowDocs(t, prReview)["steps/review.md"]
	n := 0
	for p, s := range docs {
		if !strings.HasPrefix(p, "agents/") {
			continue
		}
		n++
		name := strings.TrimSuffix(path.Base(p), ".md")
		checkAgent(t, p, name, s)
		if !strings.Contains(docs["topics/agent-review.md"], "`"+name+"`") {
			t.Errorf("topics/agent-review.md doesn't tell to use %s", name)
		}
		if !strings.Contains(prReviewSteps, "`"+name+"`") {
			t.Errorf("steps/review.md of pr-review doesn't tell to use %s", name)
		}
	}
	if n == 0 {
		t.Fatal("no agent is found")
	}
}

// checkAgent checks the definition s of the agent name at p.
func checkAgent(t *testing.T, p, name, s string) {
	t.Helper()
	rest, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		t.Errorf("%s doesn't start with the front matter", p)
		return
	}
	header, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		t.Errorf("the front matter of %s isn't closed", p)
		return
	}
	fm := map[string]string{}
	if err := yaml.Unmarshal([]byte(header), &fm); err != nil {
		t.Errorf("parse the front matter of %s: %v", p, err)
		return
	}
	if fm["description"] == "" {
		t.Errorf("%s has no description", p)
	}
	delete(fm, "description")
	// A model isn't set, so that an agent runs on the model of the session by default.
	if diff := cmp.Diff(map[string]string{"name": name, "tools": "Bash, Read"}, fm); diff != "" {
		t.Errorf("the front matter of %s (-want +got):\n%s", p, diff)
	}
	if strings.TrimSpace(body) == "" {
		t.Errorf("%s has no instructions", p)
	}
}
