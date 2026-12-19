# Contributing

Please read the following document.

- https://github.com/suzuki-shunsuke/oss-contribution-guide

## Guides

- Don't use `testify` for writing tests. Use `google/go-cmp` instead.
- Don't use afero.
- Internal test files: append `_internal_test.go` for internal testing
- Logging: Use slog and [slog-error](https://github.com/suzuki-shunsuke/slog-error).
- Package layout under `pkg/`:
  - `cli/<name>` — the CLI interface and DI (flags, args, wiring).
  - `controller/<name>` — the core logic behind a command.
  - `herdr`, `mo`, `task`, ... — supporting packages that the controllers call into.

## Browser tests

The tests of `pkg/controller/serve` include browser tests, which check the JavaScript of the page of `saki serve` by driving headless Chrome.
They run with `go test ./...` like the other tests, and need Google Chrome or Chromium.

- Where Chrome is looked for
  - Linux: `google-chrome` in `PATH` first, then the names and paths that [chromedp](https://github.com/chromedp/chromedp) looks for, such as `headless_shell` and `chromium` in `PATH` and `/usr/bin/google-chrome`
  - macOS: Google Chrome.app or Chromium.app in `/Applications`, then `google-chrome` in `PATH`. The `chromium` command of Homebrew isn't looked for
- When Chrome isn't found, the browser tests are skipped, unless the environment variable `CI` is set (GitHub Actions sets it), where they fail
- When Chrome is found but doesn't start, the browser tests fail
- `go test -short ./...` skips the browser tests
