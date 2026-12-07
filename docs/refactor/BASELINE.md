# Refactor baseline

- Date: 2026-12-07
- Commit: `3e317d945265abd582c2c28f208e4bf7bef1899f`
- Branch: `refactor`
- Go: 1.27 (see `go.mod`)

This file records the coverage and test safety net captured before the
`pkg/git` file split. Phase 0 only adds tests and documentation; it does not
change production behaviour.

## Why two coverage runs

All tests live in external `test/` packages (`package <name>_test`), so the
exact baseline command only instruments the package under test and sees no
statements from the source packages:

```sh
go test ./... -race -coverprofile=coverage.out
```

Result: every source package reports `0.0% of statements` and every test
package reports `[no statements]`, for a total of `0.0%`.

To get numbers that can actually be compared before and after the refactor,
a second run instruments every package:

```sh
go test ./... -race -coverpkg=./... -coverprofile=/tmp/opencode/coverage-all.out
```

Result: `total: 70.6%`.

## Per-package coverage

`go test ./... -race -coverprofile=coverage.out` (exact command above):

| Package | Coverage |
| --- | --- |
| cmd/api | 0.0% |
| cmd/koala | 0.0% |
| internal/assistant | 0.0% |
| internal/cli | 0.0% |
| internal/config | 0.0% |
| internal/llm | 0.0% |
| internal/prompt | 0.0% |
| internal/repository | 0.0% |
| internal/session | 0.0% |
| internal/tool | 0.0% |
| pkg/anthropic | 0.0% |
| pkg/gemini | 0.0% |
| pkg/git | 0.0% |
| pkg/logger | 0.0% |
| pkg/middleware | 0.0% |
| pkg/openai | 0.0% |
| pkg/response | 0.0% |
| pkg/utils | 0.0% |
| pkg/validator | 0.0% |
| total | **0.0%** |

`go test ./... -race -coverpkg=./... -coverprofile=/tmp/opencode/coverage-all.out`
(statement coverage attributed back to the source packages):

| Package | Coverage | Covered / total |
| --- | --- | --- |
| cmd/api | 0.0% | 0/73 |
| cmd/koala | 0.0% | 0/4 |
| internal/assistant | 84.6% | 297/351 |
| internal/cli | 59.8% | 1849/3090 |
| internal/config | 68.1% | 186/273 |
| internal/llm | 66.7% | 8/12 |
| internal/prompt | 96.2% | 25/26 |
| internal/repository | 89.7% | 295/329 |
| internal/session | 78.0% | 167/214 |
| internal/tool | 78.9% | 1116/1415 |
| pkg/anthropic | 85.5% | 100/117 |
| pkg/gemini | 76.9% | 190/247 |
| pkg/git | 85.5% | 558/653 |
| pkg/logger | 73.5% | 25/34 |
| pkg/middleware | 22.9% | 8/35 |
| pkg/openai | 87.7% | 186/212 |
| pkg/response | 58.6% | 17/29 |
| pkg/utils | 100.0% | 1/1 |
| pkg/validator | 81.2% | 26/32 |
| total | **70.6%** | — |

`pkg/git` is the package being split, so its numbers are the ones to watch:
85.5% (558/653). The desired outcome of the split is identical coverage,
because no statements are added or removed.

## Golden snapshots

Added in the same phase:

- `internal/cli/test/golden_test.go`
- `internal/cli/test/testdata/split_transcript.golden`
- `internal/cli/test/testdata/inline_transcript.golden`
- `internal/cli/test/testdata/split_permission.golden`
- `internal/cli/test/testdata/inline_permission.golden`
- `internal/cli/test/testdata/format_tool_output.golden`

Rendering is deterministic: a fixed clock (`2026-12-07T09:30:00Z`), a fixed
status-phrase seed, true-colour profile, and a fixed 120×40 terminal. The
snapshots cover:

- split `View()` with user message, Markdown answer (heading, list, code,
  table), and tool calls/results for `git_status`, `git_diff`,
  `git_ops analyze_diff`, `read_file`, and `grep`
- inline `View()` for the same scenario, including printed scrollback
- the permission card in both split and inline mode
- `formatToolOutput` for every formatter, including each `git_ops` action

Commands:

```sh
make golden        # go test ./internal/cli/test -run Golden -count=1
make golden-update # same, plus -update to rewrite the files
```

After the `pkg/git` split the goldens must keep passing without `-update`.

## Known baseline adjustment

Two pre-existing CLI tests asserted a stale palette. Their expectations were
aligned to the current bright theme before the goldens were captured, so the
baseline reflects the code as it actually renders today. No production colour
values changed.
