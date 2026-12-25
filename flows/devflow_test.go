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
	devFlow = "dev-flow/"
	// core is the file of the core instructions of dev-flow, which `saki skill show dev-flow`
	// prints.
	core = "SKILL.md"
	// maxChars is the size a file of dev-flow must be less than. The Bash tool of Claude Code
	// doesn't return a longer output at once by default.
	maxChars = 30000
)

// devFlowDocs returns the Markdown files of dev-flow by their paths relative to dev-flow.
func devFlowDocs(t *testing.T) map[string]string {
	t.Helper()
	docs := map[string]string{}
	for _, p := range files(t) {
		rel, ok := strings.CutPrefix(p, devFlow)
		if !ok || path.Ext(p) != ".md" {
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

// TestDevFlow_size checks that an agent can read each file at once.
func TestDevFlow_size(t *testing.T) {
	t.Parallel()
	for p, s := range devFlowDocs(t) {
		if n := utf8.RuneCountInString(s); n >= maxChars {
			t.Errorf("%s has %d characters: keep it less than %d by moving instructions not every reader needs to another file", p, n, maxChars)
		}
	}
}

// isPart reports whether p is a file of instructions split from the core instructions.
func isPart(p string) bool {
	return strings.HasPrefix(p, "steps/") || strings.HasPrefix(p, "topics/")
}

// TestDevFlow_index checks that the core instructions tell when to read every file split from
// them, and that every such file leads its reader to the core instructions.
func TestDevFlow_index(t *testing.T) {
	t.Parallel()
	docs := devFlowDocs(t)
	_, index, ok := strings.Cut(docs[core], "\n### Files for Each Stage\n")
	if !ok {
		t.Fatal("the index isn't found")
	}
	index, _, _ = strings.Cut(index, "\n## ")
	const note = "This is a part of the instructions of dev-flow. \"The core instructions\" means what `saki skill show dev-flow` prints."
	n := 0
	for p, s := range docs {
		if !isPart(p) {
			continue
		}
		n++
		if !strings.Contains(index, "`"+p+"`") {
			t.Errorf("%s isn't in the index of the core instructions", p)
		}
		if lines := strings.SplitN(s, "\n", 4); len(lines) < 4 || !strings.HasPrefix(lines[2], note) {
			t.Errorf("%s doesn't start with a title and the note about the core instructions", p)
		}
	}
	if n == 0 {
		t.Fatal("no file is split from the core instructions")
	}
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
	docs := devFlowDocs(t)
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
			p := task.Guide(typ, status)
			if p == "" {
				continue
			}
			want[typ+" "+status] = p
			if _, ok := docs[p]; !ok {
				t.Errorf("the file %s for %s %s isn't found", p, typ, status)
			}
		}
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the table of the core instructions (-task.Guide +table):\n%s", diff)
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

// TestDevFlow_sections checks that the sections the files refer to exist, so that a section
// moved to another file doesn't leave a reference that leads nowhere.
func TestDevFlow_sections(t *testing.T) {
	t.Parallel()
	docs := devFlowDocs(t)
	n := 0
	for p, s := range docs {
		for _, m := range sectionRef.FindAllStringSubmatch(s, -1) {
			n++
			target := m[2]
			if target == "the core instructions" {
				target = core
			}
			if !slices.Contains(headings(docs[target]), m[1]) {
				t.Errorf("%s refers to %s, which doesn't exist", p, m[0])
			}
		}
		for _, m := range localRef.FindAllStringSubmatch(s, -1) {
			if m[2] == "" && !slices.Contains(headings(s), m[1]) {
				t.Errorf("%s refers to %q without its file, but it isn't in the same file", p, m[1])
			}
		}
	}
	if n == 0 {
		t.Fatal("no reference is found")
	}
}

// TestDevFlow_notifySection checks that the file the prompt of a pull request event tells has
// the section the prompt tells to follow.
func TestDevFlow_notifySection(t *testing.T) {
	t.Parallel()
	if !slices.Contains(headings(devFlowDocs(t)["topics/pr-event.md"]), "When Notified of a Pull Request Event") {
		t.Error("topics/pr-event.md should have the section")
	}
}
