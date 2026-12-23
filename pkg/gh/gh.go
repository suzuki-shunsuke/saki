// Package gh runs the GitHub CLI.
package gh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// timeout limits a gh command, so that a hung network call doesn't block the agent.
const timeout = 30 * time.Second

// graphQLTimeout limits gh api graphql, which fetches many pull requests at once.
const graphQLTimeout = 2 * time.Minute

// Client runs gh.
type Client struct {
	command string
	// mu runs one gh at a time. saki serve runs it from several goroutines, and gh can be a
	// wrapper getting a token, which may fail when it runs in parallel.
	mu sync.Mutex
}

// New creates a Client running the gh command in PATH.
func New() *Client {
	return &Client{command: "gh"}
}

var errEmptyLogin = errors.New("gh api /user returned an empty login")

// Login returns the login of the owner of gh's token, with "gh api /user".
func (c *Client) Login(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// The command and the arguments are fixed and there is no shell.
	cmd := exec.CommandContext(ctx, c.command, "api", "/user", "--jq", ".login") //nolint:gosec
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if s := strings.TrimSpace(stderr.String()); s != "" {
			return "", fmt.Errorf("run gh api /user: %s: %w", s, err)
		}
		return "", fmt.Errorf("run gh api /user: %w", err)
	}
	login := strings.TrimSpace(stdout.String())
	if login == "" {
		return "", errEmptyLogin
	}
	return login, nil
}

// GraphQL runs the GraphQL query with "gh api graphql" and returns its output. gh exits
// with an error when the response has errors, even when it has data for the rest of the
// query, such as when one of the pull requests isn't found. So the output is returned
// whenever it's JSON, and the caller tells the errors apart. Otherwise the error is returned.
func (c *Client) GraphQL(ctx context.Context, query string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, graphQLTimeout)
	defer cancel()
	// The command is fixed and there is no shell. The query is one argument.
	cmd := exec.CommandContext(ctx, c.command, "api", "graphql", "-f", "query="+query) //nolint:gosec
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	out := bytes.TrimSpace(stdout.Bytes())
	if err == nil || (len(out) > 0 && json.Valid(out)) {
		return out, nil
	}
	if s := strings.TrimSpace(stderr.String()); s != "" {
		return nil, fmt.Errorf("run gh api graphql: %s: %w", s, err)
	}
	return nil, fmt.Errorf("run gh api graphql: %w", err)
}
