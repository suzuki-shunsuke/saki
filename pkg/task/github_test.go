package task_test

import (
	"testing"

	"github.com/suzuki-shunsuke/saki/pkg/task"
)

func TestShortGitHubRef(t *testing.T) {
	t.Parallel()
	tests := []struct {
		url  string
		want string
		ok   bool
	}{
		{url: "https://github.com/suzuki-shunsuke/saki", want: "suzuki-shunsuke/saki", ok: true},
		{url: "https://github.com/suzuki-shunsuke/saki/issues/1", want: "suzuki-shunsuke/saki#1", ok: true},
		{url: "https://github.com/suzuki-shunsuke/saki/pull/105", want: "suzuki-shunsuke/saki#105", ok: true},
		// One trailing slash is allowed.
		{url: "https://github.com/suzuki-shunsuke/saki/", want: "suzuki-shunsuke/saki", ok: true},
		{url: "https://github.com/suzuki-shunsuke/saki/pull/105/", want: "suzuki-shunsuke/saki#105", ok: true},
		{url: "https://github.com/suzuki-shunsuke/saki//"},
		{url: "http://github.com/suzuki-shunsuke/saki"},
		{url: "https://github.com/suzuki-shunsuke"},
		{url: "https://github.com/suzuki-shunsuke/saki/issues"},
		{url: "https://github.com/suzuki-shunsuke/saki/blob/main/README.md"},
		{url: "https://github.com/suzuki-shunsuke/saki/pull/105/files"},
		{url: "https://github.com/suzuki-shunsuke/saki/issues/1#issuecomment-2"},
		{url: "https://github.com/suzuki-shunsuke/saki?tab=readme"},
		{url: "https://github.com/suzuki-shunsuke/saki/pull/abc"},
		{url: "https://example.com/suzuki-shunsuke/saki"},
		{url: "https://github.com.example.com/suzuki-shunsuke/saki"},
	}
	for _, tt := range tests {
		got, ok := task.ShortGitHubRef(tt.url)
		if got != tt.want || ok != tt.ok {
			t.Errorf("task.ShortGitHubRef(%q) = (%q, %v), want (%q, %v)", tt.url, got, ok, tt.want, tt.ok)
		}
	}
}
