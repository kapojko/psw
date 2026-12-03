# psw - PowerShell What?

CLI utility that sends PowerShell-related questions to an LLM and returns commands.

## Dependencies

- github.com/spf13/cobra - CLI framework
- github.com/sashabaranov/go-openai - OpenAI-compatible API client

## Build, Test & Run

```bash
go build ./cmd/psw
go test ./...
./psw --help
```

## Important Rules

- When modifying code structure, always update `docs/CODE.md` to reflect changes.
- NEVER commit without explicit order

## Versioning

- The version lives in `internal/cli/version.go` (`cli.Version`) — that is the only place to update it. It is surfaced via the `psw --version` flag.
- Update the version **only on explicit user command**.
- A commit that updates the version must start its commit message with the version number in square brackets, e.g. `[1.0] fix: ...`.
