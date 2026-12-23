package serve_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/suzuki-shunsuke/saki/pkg/cli/flag"
	"github.com/suzuki-shunsuke/saki/pkg/cli/serve"
)

func TestNew_reviewRequestPollInterval(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		args  []string
		want  time.Duration
		isErr bool
	}{
		{name: "default", args: []string{}, want: 5 * time.Minute},
		{name: "off", args: []string{"--review-request-poll-interval", "0"}},
		{name: "negative", args: []string{"--review-request-poll-interval", "-1s"}, isErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got *serve.Args
			cmd := serve.New(nil, &flag.GlobalFlags{}, "", func(_ context.Context, args *serve.Args) error {
				got = args
				return nil
			})
			cmd.SetArgs(tt.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			err := cmd.Execute()
			if tt.isErr {
				if err == nil || got != nil {
					t.Fatalf("err = %v, the action ran = %v", err, got != nil)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.ReviewRequestPollInterval != tt.want || got.PRPollInterval != 5*time.Minute {
				t.Errorf("intervals = %v, %v", got.ReviewRequestPollInterval, got.PRPollInterval)
			}
		})
	}
}
