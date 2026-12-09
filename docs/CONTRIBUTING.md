# Contributing

Koala is a Go project. Small, focused changes with tests are easier to review
and safer to ship. This file describes the checks every change must pass and the
limits the repository enforces.

## Requirements

- Go 1.27.4 or newer (see `go.mod`).
- `golangci-lint` 2.x. Install with:

  ```sh
  go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
  ```

## Before every commit

Run the same five gates CI runs:

```sh
go test ./... -race
go vet ./...
golangci-lint run ./...
make golden
make coverage-check
```

`make lint` is a shortcut for `golangci-lint run ./...`.

All five must pass before you commit. Do not use `--no-verify` to skip them.

## Tests

- Unit and integration tests live in a `test/` subpackage and use the black-box
  package name (`package assistant_test`). This keeps the public surface honest.
- The one documented exception is `internal/cli/tui/*_test.go`, which uses
  `package tui` (white-box) because Bubble Tea state is not worth exporting only
  for tests.
- Add a focused test for every behaviour change. Bug fixes need a test that
  fails before the fix.
- `internal/archtest/filelen_test.go` and the `go list` import-boundary tests are
  part of `go test ./...`; they enforce the architecture rules described in
  `docs/CLEAN_ARCHITECTURE.md`.

## Golden files

`make golden` renders fixed CLI/TUI scenarios and compares them byte-for-byte
with the files in `internal/cli/tui/testdata`. A normal change must pass without
`-update`.

When a rendering change is intentional:

```sh
make golden-update
git diff internal/cli/tui/testdata
```

Review every changed line, then commit the snapshots with the code and explain
in the commit message why the output changed. Never update a golden just to make
a failing test pass.

## File and function limits

- A non-test Go file must stay at or below **400 lines**
  (`internal/archtest/filelen_test.go`). Split by responsibility rather than
  growing one file.
- A function should stay at or below **60 lines and 40 statements** (`funlen`),
  cognitive complexity **20** (`gocognit`), cyclomatic complexity **15**
  (`gocyclo`), and nesting **5** (`nestif`).
- The only allowlisted file-length exceptions are data tables:
  `internal/cli/tui/phrases.go` and `internal/projectscan/frameworks.go`. A data
  table may also exceed the function-length rule; that exception is scoped in
  `.golangci.yml`.

Prefer extracting a named helper over adding a `//nolint`. If a directive is
unavoidable, use the narrowest linter and add a one-line reason:

```go
//nolint:gosec // path was resolved and sandboxed by safePath
```

The current directives are all `gosec` (with two `errorlint`) and each one
documents why the flagged operation is safe.

## Import boundaries

`depguard` in `.golangci.yml` enforces the dependency map in
`docs/CLEAN_ARCHITECTURE.md`:

- `pkg/*` never imports `internal/*`.
- `pkg/llm` imports only the standard library.
- Provider adapters do not import each other.
- `internal/cli/render` stays pure (no I/O, no `app`/`tui`/`cli`).
- `internal/cli/app` does not import Cobra, Bubble Tea, or `tui`.
- `internal/cli/tui` does not import Cobra or the command package.

If a new import is rejected, move the code to the layer that owns it instead of
weakening the rule.

## Coverage

`make coverage-check` runs the tests with `-coverpkg=./...` and requires at least
**72%** total statement coverage. New behaviour should come with tests; do not
lower the gate to land a change.

## Commits

- Use Conventional Commits: `feat:`, `fix:`, `refactor:`, `test:`, `docs:`,
  `chore:`.
- Keep each commit buildable and green on all five gates.
- Explain the why in the body when the diff alone is not obvious, especially for
  golden updates and deliberate config changes.
- Do not mix formatting-only changes with behaviour changes.

## Adding a tool, provider, or formatter

Step-by-step instructions live in
[docs/CLEAN_ARCHITECTURE.md](CLEAN_ARCHITECTURE.md#adding-things).

## Release

Releases are cut from `main` after the `refactor` work is reviewed and merged.
The version lives in `internal/version/version.go` and `Makefile` (`VERSION`);
the changelog is `CHANGELOG.md`.
