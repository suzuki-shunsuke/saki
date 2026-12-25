package flows_test

import (
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/flows"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

const (
	devFlow  = "dev-flow"
	prReview = "pr-review"
	// prExplanation is a skill of one file, which uses the shared files on the PR Explanation.
	prExplanation = "pr-explanation"
	shared        = "shared/"
	// core is the file of the core instructions of a flow, which `saki skill show <flow>`
	// prints.
	core = "SKILL.md"
	// maxChars is the size a file of a flow must be less than. The Bash tool of Claude Code
	// doesn't return a longer output at once by default.
	maxChars = 30000
)

// flowNames returns the flows whose instructions are split into files.
func flowNames() []string {
	return []string{devFlow, prReview}
}

// flowDocs returns the Markdown files an agent following the flow can read by the paths given
// to `saki skill show <flow> <path>`: the files of the flow and the shared files.
func flowDocs(t *testing.T, flow string) map[string]string {
	t.Helper()
	docs := map[string]string{}
	for _, p := range files(t) {
		rel, ok := strings.CutPrefix(p, flow+"/")
		if !ok && !strings.HasPrefix(p, shared) || path.Ext(p) != ".md" {
			continue
		}
		b, err := fs.ReadFile(flows.FS, p)
		if err != nil {
			t.Fatal(err)
		}
		docs[rel] = string(b)
	}
	if docs[core] == "" {
		t.Fatal("the core instructions aren't found")
	}
	return docs
}

// TestFlows_size checks that an agent can read each file at once.
func TestFlows_size(t *testing.T) {
	t.Parallel()
	for _, flow := range flowNames() {
		for p, s := range flowDocs(t, flow) {
			if n := utf8.RuneCountInString(s); n >= maxChars {
				t.Errorf("%s of %s has %d characters: keep it less than %d by moving instructions not every reader needs to another file", p, flow, n, maxChars)
			}
		}
	}
}

// isPart reports whether p is a file of instructions split from the core instructions.
func isPart(p string) bool {
	return strings.HasPrefix(p, "steps/") || strings.HasPrefix(p, "topics/")
}

// hasNote reports whether the document s has a title and then a paragraph starting with note.
func hasNote(s, note string) bool {
	lines := strings.SplitN(s, "\n", 4)
	return len(lines) == 4 && strings.HasPrefix(lines[0], "# ") && strings.HasPrefix(lines[2], note)
}

// index returns the section of the core instructions telling when to read each file.
func index(t *testing.T, docs map[string]string) string {
	t.Helper()
	_, s, ok := strings.Cut(docs[core], "\n## How to Read the Instructions\n")
	if !ok {
		t.Fatal("the index isn't found")
	}
	s, _, _ = strings.Cut(s, "\n## ")
	return s
}

// TestFlows_index checks that the core instructions tell when to read every file split from
// them, and that every such file leads its reader to the core instructions.
func TestFlows_index(t *testing.T) {
	t.Parallel()
	for _, flow := range flowNames() {
		docs := flowDocs(t, flow)
		idx := index(t, docs)
		note := "This is a part of the instructions of " + flow + ". \"The core instructions\" means what `saki skill show " + flow + "` prints."
		n := 0
		for p, s := range docs {
			if !isPart(p) {
				continue
			}
			n++
			if !strings.Contains(idx, "`"+p+"`") {
				t.Errorf("%s isn't in the index of the core instructions of %s", p, flow)
			}
			if !hasNote(s, note) {
				t.Errorf("%s of %s doesn't start with a title and the note about the core instructions", p, flow)
			}
		}
		if n == 0 {
			t.Fatalf("no file is split from the core instructions of %s", flow)
		}
	}
}

// partRef matches the path of a file split from the core instructions of a flow.
var partRef = regexp.MustCompile(`\b(?:steps|topics)/[a-z-]+\.md`)

// sharedBy returns the two skills sharing the shared file p, in the order its note tells them.
func sharedBy(p string) []string {
	if strings.HasPrefix(p, "shared/pr-explanation") {
		return []string{prReview, prExplanation}
	}
	return []string{devFlow, prReview}
}

// TestFlows_shared checks that the skills sharing each shared file lead to it, and that the
// shared files tell which skills share them and don't refer to a file only one of them has.
func TestFlows_shared(t *testing.T) {
	t.Parallel()
	for _, flow := range []string{devFlow, prReview, prExplanation} {
		docs := flowDocs(t, flow)
		n := 0
		for p, s := range docs {
			if !strings.HasPrefix(p, shared) || !slices.Contains(sharedBy(p), flow) {
				continue
			}
			n++
			if !hasNote(s, "This file is shared by "+strings.Join(sharedBy(p), " and ")+".") {
				t.Errorf("%s doesn't start with a title and the note that it's shared by %v", p, sharedBy(p))
			}
			if m := partRef.FindString(s); m != "" {
				t.Errorf("%s refers to %s, which is a file of a flow", p, m)
			}
			if !ledTo(docs, p) {
				t.Errorf("no file of %s leads to %s", flow, p)
			}
		}
		if n == 0 {
			t.Fatal("no shared file is found")
		}
	}
}

// ledTo reports whether a file of the flow leads to the shared file target. A reference from
// another shared file doesn't count, because every skill has it even if the skill itself doesn't
// lead to target. Only the HTML guide is led to by the shared file on the PR Explanation.
func ledTo(docs map[string]string, target string) bool {
	if target == "shared/pr-explanation-html.md" {
		return strings.Contains(docs["shared/pr-explanation.md"], target)
	}
	for p, s := range docs {
		if !strings.HasPrefix(p, shared) && strings.Contains(s, target) {
			return true
		}
	}
	return false
}

var codePattern = regexp.MustCompile("`([^`]+)`")

func codes(s string) []string {
	matches := codePattern.FindAllStringSubmatch(s, -1)
	list := make([]string, len(matches))
	for i, m := range matches {
		list[i] = m[1]
	}
	return list
}

// TestDevFlow_stages checks that the table of the files for each stage is the same as
// task.Guide, which decides the file that `saki task` prints.
func TestDevFlow_stages(t *testing.T) {
	t.Parallel()
	docs := flowDocs(t, devFlow)
	_, table, _ := strings.Cut(docs[core], "| `type` | `status` | File |\n")
	table, _, _ = strings.Cut(table, "\n\n")
	got := map[string]string{}
	for line := range strings.Lines(table) {
		cells := strings.Split(line, "|")
		if len(cells) != 5 {
			t.Fatalf("a row of the table should have 3 cells: %s", line)
		}
		for _, typ := range codes(cells[1]) {
			for _, status := range codes(cells[2]) {
				got[typ+" "+status] = codes(cells[3])[0]
			}
		}
	}
	want := map[string]string{}
	for _, typ := range task.Types {
		statuses, _ := task.Statuses(typ)
		for _, status := range statuses {
			g := task.Guide(typ, status)
			if g.Flow != devFlow {
				continue
			}
			want[typ+" "+status] = g.Path
			if _, ok := docs[g.Path]; !ok {
				t.Errorf("the file %s for %s %s isn't found", g.Path, typ, status)
			}
		}
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the table of the core instructions (-task.Guide +table):\n%s", diff)
	}
}

// TestPRReview_stages checks that the files task.Guide returns for a review are in the index of
// the core instructions of pr-review.
func TestPRReview_stages(t *testing.T) {
	t.Parallel()
	idx := index(t, flowDocs(t, prReview))
	statuses, _ := task.Statuses(task.TypePRReview)
	n := 0
	for _, status := range statuses {
		g := task.Guide(task.TypePRReview, status)
		if g.Path == "" {
			continue
		}
		n++
		if g.Flow != prReview || !strings.Contains(idx, "`"+g.Path+"`") {
			t.Errorf("%s of %s for %s isn't in the index", g.Path, g.Flow, status)
		}
	}
	if n == 0 {
		t.Fatal("no status has a file")
	}
}

// headings returns the headings of a Markdown document, without those in code blocks.
func headings(s string) []string {
	var list []string
	fence := ""
	for line := range strings.Lines(s) {
		line = strings.TrimSpace(line)
		switch {
		case fence != "":
			if line == fence {
				fence = ""
			}
		case strings.HasPrefix(line, "```"):
			fence = line[:len(line)-len(strings.TrimLeft(line, "`"))]
		case strings.HasPrefix(line, "#"):
			list = append(list, strings.TrimSpace(strings.TrimLeft(line, "#")))
		}
	}
	return list
}

var (
	// sectionRef matches a reference to a section of another file.
	sectionRef = regexp.MustCompile(`"([^"]+)" in (the core instructions|[a-z]+/[a-z-]+\.md)`)
	// localRef matches a reference to a section with "see", with the file if it has one.
	localRef = regexp.MustCompile(`[Ss]ee "([^"]+)"( in )?`)
)

// TestDevFlow_noExplanation checks that dev-flow leaves writing the PR Explanation to the skill
// pr-explanation, and doesn't lead to how to write it.
func TestDevFlow_noExplanation(t *testing.T) {
	t.Parallel()
	docs := flowDocs(t, devFlow)
	if !strings.Contains(index(t, docs), "`saki skill show pr-explanation`") {
		t.Error("the index of the core instructions should lead to the skill pr-explanation")
	}
	for p, s := range docs {
		if !strings.HasPrefix(p, shared) && strings.Contains(s, "shared/pr-explanation") {
			t.Errorf("%s leads to how to write the PR Explanation", p)
		}
	}
}

// TestFlows_sections checks that the sections the files refer to exist, so that a section
// moved to another file doesn't leave a reference that leads nowhere.
func TestFlows_sections(t *testing.T) {
	t.Parallel()
	for _, flow := range flowNames() {
		docs := flowDocs(t, flow)
		n := 0
		for p, s := range docs {
			n += checkSections(t, flow, docs, p, s)
		}
		if n == 0 {
			t.Fatalf("no reference is found in %s", flow)
		}
	}
}

// checkSections checks the references of the document s at p, and returns the number of those
// to a section of another file.
func checkSections(t *testing.T, flow string, docs map[string]string, p, s string) int {
	t.Helper()
	refs := sectionRef.FindAllStringSubmatch(s, -1)
	for _, m := range refs {
		target := m[2]
		if target == "the core instructions" {
			target = core
		}
		if !slices.Contains(headings(docs[target]), m[1]) {
			t.Errorf("%s of %s refers to %s, which doesn't exist", p, flow, m[0])
		}
	}
	for _, m := range localRef.FindAllStringSubmatch(s, -1) {
		if m[2] == "" && !slices.Contains(headings(s), m[1]) {
			t.Errorf("%s of %s refers to %q without its file, but it isn't in the same file", p, flow, m[1])
		}
	}
	return len(refs)
}

// TestFlows_notifySection checks that the file the prompt of a pull request event tells has
// the section the prompt tells to follow.
func TestFlows_notifySection(t *testing.T) {
	t.Parallel()
	for _, flow := range flowNames() {
		if !slices.Contains(headings(flowDocs(t, flow)["topics/pr-event.md"]), "When Notified of a Pull Request Event") {
			t.Errorf("topics/pr-event.md of %s should have the section", flow)
		}
	}
}
