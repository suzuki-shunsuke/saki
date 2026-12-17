package serve

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestParseNotifyText(t *testing.T) {
	t.Parallel()
	const pr = "https://github.com/aquaproj/aqua/pull/1"
	tests := []struct {
		name string
		text string
		want *prEvent
	}{
		{
			name: "pull request",
			text: "notify " + pr,
			want: &prEvent{owner: "aquaproj", repo: "aqua", number: "1", kind: "updated", url: pr},
		},
		{
			name: "spaces around and between, path and query dropped",
			text: "\n notify\t\u3000" + pr + "/files?w=1 \n",
			want: &prEvent{owner: "aquaproj", repo: "aqua", number: "1", kind: "updated", url: pr},
		},
		{
			name: "comment",
			text: "notify " + pr + "#issuecomment-7799894128",
			want: &prEvent{owner: "aquaproj", repo: "aqua", number: "1", kind: "comment", url: pr + "#issuecomment-7799894128"},
		},
		{
			name: "review",
			text: "notify " + pr + "#pullrequestreview-6386854998",
			want: &prEvent{owner: "aquaproj", repo: "aqua", number: "1", kind: "review", url: pr + "#pullrequestreview-6386854998"},
		},
		{
			name: "review comment, from the files tab",
			text: "notify " + pr + "/files#discussion_r4469085315",
			want: &prEvent{owner: "aquaproj", repo: "aqua", number: "1", kind: "review comment", url: pr + "#discussion_r4469085315"},
		},
		{name: "unknown fragment", text: "notify " + pr + "#top"},
		{name: "fragment without number", text: "notify " + pr + "#issuecomment-"},
		{name: "text after the URL", text: "notify " + pr + " please"},
		{name: "no space after notify", text: "notify" + pr},
		{name: "upper case", text: "Notify " + pr},
		{name: "not a pull request", text: "notify https://github.com/aquaproj/aqua/issues/1"},
		{name: "no URL", text: "notify "},
		{name: "plain URL", text: pr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := parseNotifyText(tt.text)
			if ok != (tt.want != nil) {
				t.Fatalf("ok = %v, want %v", ok, tt.want != nil)
			}
			if diff := cmp.Diff(tt.want, got, cmp.AllowUnexported(prEvent{})); diff != "" {
				t.Errorf("event (-want +got):\n%s", diff)
			}
		})
	}
}

func TestPREventMatches(t *testing.T) {
	t.Parallel()
	ev := &prEvent{owner: "aquaproj", repo: "aqua", number: "12"}
	tests := []struct {
		u    string
		want bool
	}{
		{u: "https://github.com/aquaproj/aqua/pull/12", want: true},
		{u: "https://github.com/AquaProj/Aqua/pull/12#issuecomment-1", want: true},
		{u: " https://github.com/aquaproj/aqua/pull/12/files ", want: true},
		{u: "https://github.com/aquaproj/aqua/pull/1"},
		{u: "https://github.com/aquaproj/aqua/pull/123"},
		{u: "https://github.com/aquaproj/aqua-registry/pull/12"},
		{u: "https://github.com/aquaproj/aqua/issues/12"},
	}
	for _, tt := range tests {
		if got := ev.matches(tt.u); got != tt.want {
			t.Errorf("matches(%q) = %v, want %v", tt.u, got, tt.want)
		}
	}
}
