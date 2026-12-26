# Car Time backend
Go backend for a car website. First feature: a list of all car
models sold in Germany, old and new.

## Undecided: ask, do not assume
- Data source for car models (maybe a third-party API)
- Database, HTTP framework, folder layout

## Commands (once go.mod exists)
- Build: `go build ./...`
- Test: `go test ./...`
- Check: `go vet ./...`
- Format: `gofmt -w .`

## Rules
- Prefer the standard library. Ask before adding a dependency.
- Return errors with context. Do not ignore them.
- Never commit API keys. Read them from environment variables.
- This repository is public. Never commit data or saved responses from a
  third-party source unless Danish confirms the licence allows it. Use
  made-up data in tests.

