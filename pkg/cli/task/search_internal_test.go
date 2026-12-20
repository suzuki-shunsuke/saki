package task

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/tasksearch"
)

func TestParseSearchArgs(t *testing.T) {
	t.Parallel()
	in := func(dir, query string, limit int) *tasksearch.Input {
		return &tasksearch.Input{TasksDir: dir, Query: query, Limit: limit}
	}
	tests := []struct {
		name   string
		args   []string
		want   *tasksearch.Input
		help   bool
		hasErr bool
	}{
		{name: "words", args: []string{"herdr", "tab"}, want: in("tasks", "herdr tab", 20)},
		{name: "exclusions aren't flags", args: []string{"herdr", "-status:done", "-tab"}, want: in("tasks", "herdr -status:done -tab", 20)},
		{name: "an exclusion first", args: []string{"-tag:x", "foo"}, want: in("tasks", "-tag:x foo", 20)},
		{name: "flags with = and a separate value", args: []string{"--limit=5", "foo", "--tasks-dir", "/t", "--log-level", "debug"}, want: in("/t", "foo", 5)},
		{name: "flags written before search", args: []string{"--log-level=debug", "--tasks-dir=/t", "--limit", "0", "foo"}, want: in("/t", "foo", 0)},
		{name: "everything after -- is the query", args: []string{"foo", "--", "--limit", "-h"}, want: in("tasks", "foo --limit -h", 20)},
		{name: "-h", args: []string{"foo", "-h"}, help: true},
		{name: "--help", args: []string{"--help"}, help: true},
		{name: "no value", args: []string{"foo", "--limit"}, hasErr: true},
		{name: "invalid limit", args: []string{"--limit", "x", "foo"}, hasErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, help, err := parseSearchArgs(tt.args)
			if tt.hasErr {
				if err == nil {
					t.Fatal("no error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if help != tt.help {
				t.Errorf("help: got %v, want %v", help, tt.help)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}
