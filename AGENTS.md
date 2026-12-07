# azpipe agent instructions

- Read `README.md`, `go.mod`, affected source and tests before editing. For YEK dumps, reconstruct the actual files and read `AGENTS.md`; never use an older snapshot. Keep diffs small, preserve behavior and avoid speculative abstractions (YAGNI).
- Keep Azure DevOps REST/SignalR behavior intact. SignalR is undocumented: never guess protocol fields. Use one stream per selected run; cancel old streams, ignore stale events, preserve log scroll position. Use REST for metadata/completed logs, not polling live log lines. Keep Stage/Job display hierarchy separate from export based on `ParentID`.
- Preserve CLI flags, configuration keys, TUI keybindings and parameter types. Never log tokens, headers, cookies, SignalR frames or sensitive pipeline data; never commit local config, credentials or logs.

## Formatting and lint

- Format changed Go files with `gofumpt` and `goimports` (tabs, idiomatic imports). Do not reformat unrelated files.
- Run `go vet ./...` as the required static analyzer. If `golangci-lint` is configured in the repository, run it using that configuration; do not assume it is installed or invent lint rules.
- Fix reported issues, not by suppressing checks or ignoring errors. Wrap relevant errors with `%w`.

## Tests

- Add or update focused regression tests for every behavior change, including success, failure and cancellation paths. Use mocks/fakes for HTTP and SignalR; do not require live Azure DevOps or secrets in unit tests.
- For TUI, cover presets and parameter type preservation, run switching, stream cancellation/stale messages, timeline hierarchy and log formatting/export. Avoid terminal ANSI dependencies in classification tests.
- Before delivering code, run from the repository root:

```sh
go test -count=1 ./...
go test -race ./...
go vet ./...
go build ./...
```

- Run `go test -race` especially for concurrency changes. Report exactly which commands passed, failed or could not run. Never claim a build, test, lint or live integration passed without executing it.
- For YEK-based code changes, deliver only a descriptive kebab-case `.patch`, validate with `git apply --check` against the exact supplied version, and summarize changed files and behavior.
