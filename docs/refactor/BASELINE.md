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

## Phase 2 results (internal/tool)

- Date: 2026-12-07
- Extraction commit: `5026485`
- Scope: `internal/tool` plus the new `internal/projectscan`

### Coverage

`make coverage-check` now uses the meaningful total:

```sh
go test ./... -coverpkg=./... -coverprofile=coverage.out
```

| Run | Before phase 2 | After phase 2 |
| --- | --- | --- |
| `-coverpkg=./...` total | 70.6% | **72.4%** |

Package-level numbers from the dedicated suites:

| Command | Coverage |
| --- | --- |
| `go test ./internal/tool/test -coverpkg=./internal/tool` | 84.9% |
| `go test ./internal/projectscan/test -coverpkg=./internal/projectscan` | 91.7% |
| `go test ./internal/tool/test -coverpkg=./internal/projectscan` | 67.5% |

The new detector tests both raise the total and give `internal/projectscan`
its own fast feedback loop; the tool suite still exercises the scanner through
`readme_generate`.

### Files and functions

| Item | Before phase 2 | After phase 2 |
| --- | --- | --- |
| Largest file | `internal/tool/readme.go` 1,295 lines | `internal/projectscan/scan.go` 319 lines |
| Largest tool file | `internal/tool/git_ops.go` 1,030 lines | `internal/tool/gitops_inspect.go` 269 lines |
| Longest function | `collectFacts` 154 lines | `ReadmeTool.write` 58 lines |
| Tool README wrapper | `readme.go` 1,295 lines | `readme.go` 210 lines + `readme_source.go` 88 + `readme_facts.go` 55 |

No function in `internal/tool` or `internal/projectscan` exceeds 60 lines after
the split. `renderProjectTree` (68 lines) was split into path insertion, tree
walking, and child sorting helpers.

### Safety nets added

- `internal/tool/test/declarations_test.go` +
  `internal/tool/test/testdata/declarations.golden` (610 lines): every tool
  name, description, and schema must stay byte-identical.
- `internal/tool/test/readme_scan_golden_test.go` +
  `internal/tool/test/testdata/readme_scan.golden` (127 lines): the full
  `readme_generate` scan payload must stay byte-identical before and after the
  `projectscan` extraction.

Both goldens pass without `-update`, and `make golden` (CLI transcripts) still
passes unchanged.

## Phase 3 results (provider-neutral LLM)

- Date: 2026-12-07
- Branch: `refactor`
- Commits:
  - `bb6e160` `test(llm): golden provider requests`
  - `b68862b` `refactor(llm): neutral types in pkg/llm`
  - `cda2840` `refactor(llm): providers as adapters`
  - `cab7e9e` `refactor(llm): internal/provider factory`
  - `fb4b6b3` `refactor(config): llm settings with gemini fallback`
- Scope: `pkg/llm` (new), `pkg/{gemini,openai,anthropic}`, `internal/provider`
  (renamed from `internal/llm`), `internal/config`, plus the consumers in
  `internal/assistant`, `internal/tool`, and `internal/cli`.

### What changed

- `pkg/llm` holds the neutral contract: `Role`, `Message`, `ToolCall`,
  `ToolResult`, `Schema`, `ToolDeclaration`, `ChatRequest`, `ChatResponse`,
  `StreamChunk`, `Usage`, `Error`, and `Client`. It imports only the standard
  library.
- `llm.RoleAssistant` keeps the wire value `"model"`. Stored session messages
  keep `session.RoleAssistant == "assistant"` so old SQLite files still load.
- Each provider package converts `pkg/llm.*` to its own wire format in
  `convert.go`. No provider imports another provider.
- `internal/llm` was renamed to `internal/provider`; `provider.New(ctx, cfg)`
  is the only place an adapter is selected.
- Shared settings moved from `gemini.*` to `llm.*`. The old keys still work as
  a fallback and print exactly one
  `config: gemini.<key> is deprecated, use llm.<key>` warning per process.

### Coverage

| Run | Before phase 3 | After phase 3 |
| --- | --- | --- |
| `make coverage-check` (`-coverpkg=./...`) total | 72.4% | **72.5%** |

The phase-3 per-package numbers for the packages that changed:

| Command | Coverage |
| --- | --- |
| `go test ./pkg/llm/test -coverpkg=./pkg/llm` | 36.2% |
| `go test ./pkg/gemini/test -coverpkg=./pkg/gemini` | 74.2% |
| `go test ./pkg/openai/test -coverpkg=./pkg/openai` | 87.7% |
| `go test ./pkg/anthropic/test -coverpkg=./pkg/anthropic` | 86.3% |

`internal/provider` is a thin factory; its branches are exercised through the
CLI and API wiring rather than a dedicated test package. The `internal/llm`
row in the tables above is this same package under its phase-2 name.

### Safety nets added

- `pkg/{gemini,openai,anthropic}/test/request_golden_test.go` +
  `testdata/chat_request.golden`: the exact HTTP request body for one request
  with a system instruction, a tool call, a tool result, and a nested tool
  schema. Bodies stay byte-identical (Gemini 804 B, OpenAI 744 B, Anthropic
  783 B).
- `internal/session/test/legacy_test.go`: writes rows with the old
  `"user"`/`"assistant"` roles, reopens the database, and reads them back.
- `pkg/llm/test/types_test.go`: pins `RoleAssistant == "model"` and the JSON
  Schema conversion.
- `pkg/llm/test/imports_test.go`: `go list -deps` proves providers do not
  import each other and `pkg/llm` stays standard-library-only.

### Files and functions

| Package | Files | Lines |
| --- | --- | --- |
| `pkg/llm` | `types.go`, `errors.go`, `client.go` | 137 + 93 + 10 = 240 |
| `pkg/gemini` | `client.go`, `convert.go`, `errors.go` | 309 + 148 + 68 = 525 |
| `pkg/openai` | `client.go`, `convert.go` | 301 + 149 = 450 |
| `pkg/anthropic` | `client.go`, `convert.go` | 147 + 116 = 263 |
| `internal/provider` | `provider.go` | 74 |

Every file stays under the ~400-line soft limit; the largest is
`pkg/gemini/client.go` at 309 lines. `pkg/openai` still has the pre-existing
75-line `streamOnce`; no new function in `pkg/llm` or `internal/provider`
exceeds 60 lines.

### User-visible config change

- Shared settings now live at `llm.timeout`, `llm.max_retries`,
  `llm.temperature`, and `llm.max_output_tokens`, with `KOALA_LLM_*`
  environment variables. Defaults are unchanged: 60s, 3, 0.7, 8192.
- `gemini.timeout`, `gemini.max_retries`, `gemini.temperature`,
  `gemini.max_output_tokens`, and their `KOALA_GEMINI_*` variables are accepted
  as fallbacks when the matching `llm.*` key is unset.
- `koala config set gemini.timeout` is canonicalized and writes `llm.timeout`;
  `config get`/`config show` report the effective `llm.*` values.
- `gemini.api_key`, `gemini.model`, and `gemini.base_url` remain Gemini
  provider settings, not shared LLM settings.

**Changelog note for the next release:** config keys moved from `gemini.*` to
`llm.*`. Existing files keep working, but Koala prints one deprecation warning
per process until they are updated.


## Phase 4a — CLI theme and render extraction

- `internal/cli/theme` holds the Night Fur palette, the tool/diff/surface
  palettes, and every lipgloss style. It imports only `lipgloss`.
- `internal/cli/render` holds pure rendering: `Markdown`, `Sanitize`,
  tool-call/result formatting, diff rendering, the mascot, welcome/help/user
  text, and preview body plus gutter. It does not import `internal/cli`,
  `internal/assistant`, `internal/session`, `internal/config`, or I/O packages.
- App-dependent renderers now take data: `render.WelcomeInfo` for the banner
  and `oldContent`/`oldOK` (plus the staging patch) for previews. File and git
  reads stay in `cli`.
- `internal/cli` shrank from 6,747 to 4,899 lines across 15 files. `theme` is
  165 lines; `render` is 1,988 lines across 14 files. The largest file is
  `render/markdown_table.go` at 282 lines.
- `internal/cli/api.go` remains for the tests that have not moved and now only
  forwards to `render`.
- Render and theme tests moved to `internal/cli/render/test` and
  `internal/cli/theme/test`, with `go list` import-boundary tests.
- Total coverage is 72.4%; `make golden` passes without `-update`.

## Phase 4b — CLI app/TUI split

- Date: 2026-12-08
- Branch: `refactor`
- Commits:
  - `028b33f` `refactor(cli): extract app package`
  - `07c3f1f` `refactor(cli): group tui model state`
  - `adf6dc4` `refactor(cli): move tui into its own package`
  - `0f6c14c` `refactor(cli): commands-only cli package`
  - `7799b3d` `test(cli): white-box tui tests, remove api.go`
  - `68922e9` `test(cli): import boundaries`
  - plus `docs: refactor phase 4b` (this document)
- Scope: `internal/cli`, `internal/cli/app`, `internal/cli/tui`, and the CLI
  tests under `internal/cli/test`.

### What changed

- `internal/cli/app` now owns application wiring and side effects:
  `Build`, confirmation handling, the git turn, commit-message generation,
  welcome/preview data, and terminal helpers. It has no Cobra or Bubble Tea
  imports.
- `internal/cli/tui` owns the whole Bubble Tea model. It is split by
  responsibility: `model.go`, `update.go`, `run.go`, `turn.go`, `slash.go`,
  `keys.go`, `menu.go`, `search.go`, `editor.go`, `dialog.go`, `permissions.go`,
  `layout.go`, `transcript.go`, `view_split.go`, `statusbar.go`, `sidebar.go`,
  `scroll.go`, `plan.go`, `status.go`, `phrases.go`, `copy.go`, and
  `tui_view.go`.
- `internal/cli` is now commands-only: `root.go` (Cobra tree, `Execute`,
  `PrintError`), `auth.go` + `connect.go`, `picker.go`, `git.go`, `chat.go`,
  `settings.go`, and `prompt.go`.
- Settings handoff is injected as
  `tui.Options.Settings func(kind, arg string) (*exec.Cmd, error)` and run with
  `tea.ExecProcess`, so terminal ownership is unchanged.
- `internal/cli/api.go` and the temporary `internal/cli/tui/testapi.go` were
  removed.

### Package sizes (production files only)

| Package | Files | Lines |
| --- | --- | --- |
| `internal/cli` | 8 | 1,302 |
| `internal/cli/app` | 6 | 454 |
| `internal/cli/tui` | 23 | 3,243 |
| `internal/cli/render` | 15 | 1,991 |
| `internal/cli/theme` | 1 | 165 |

The three packages that used to be the single `cli` package total 4,999 lines
(1,302 + 454 + 3,243), close to the 4,899 lines recorded after phase 4a. The
~100-line difference is the injected `Options`, moved test seams, and the
function splits below.

### Files and functions

| Item | Before phase 4b | After phase 4b |
| --- | --- | --- |
| Largest file | `internal/cli/auth.go` 390 lines | `internal/cli/auth.go` 316 lines |
| Longest function | `(*model).handleKey` 165 lines | `render.ToolLabel` / `app.Build` / `newRootCmd` 63 lines |

Long functions split in this phase: `handleKey` into split/menu/shortcut/
interrupt/escape handlers, `connect` into provider/base-URL/key/save helpers,
`consume` into `replState` methods, `submit` into `runCommand` and
`clearConversation`, and `sidebarSections` into branch/changes/plan/context
helpers. The phrase tables and table-driven tests are the only intentional
exceptions to the ~60-line soft target.

### Golden snapshots

The five golden files moved unchanged from `internal/cli/test/testdata` to
`internal/cli/tui/testdata`. SHA-256 before and after the move:

| File | SHA-256 |
| --- | --- |
| `format_tool_output.golden` | `245fa66abe68d838b0eeef96c9a733b9fcc28eeb8a6e6acf049eeb62ed5a2cfe` |
| `inline_permission.golden` | `84043ab93ba12658e38ba943151b9f04ffa5c1d6f3c3ccc07d01115dd2aa2193` |
| `inline_transcript.golden` | `3272a1203a8ab59b01e5ef3c4de27f82ef667be126362e9edeba1e2941d7a15b` |
| `split_permission.golden` | `94ef04edd9cbd26f358f9f34075ad3f8b2683003fd5bf3797eb9499db8137572` |
| `split_transcript.golden` | `8f5a5cbac86a832703abec1c300090f30361107c8a27752ee55048016e4595b8` |

`make golden` and `make golden-update` now run
`go test ./internal/cli/tui -run Golden -count=1`. All five files pass without
`-update`.

### Tests

- TUI tests moved to `internal/cli/tui/*_test.go` as `package tui` (white-box),
  with `testdata/` alongside. This is the documented exception to the repo's
  black-box `test/` convention: Bubble Tea state (dialog, undo, viewport,
  sidebar) is not worth exporting only for tests.
- `auth_test.go` and `e2e_test.go` remain black-box in `internal/cli/test`.
  The e2e test now uses `app.Build`, `tui.Run`, and `tui.DialogGuard`.
- `internal/cli/test/imports_test.go` adds `go list` boundary checks: `theme`
  has no internal imports; `render` only imports `theme` and `pkg/llm`;
  `app` does not import `cli`, `tui`, `cobra`, or Bubble Tea; `tui` does not
  import `cli` or `cobra`.

### Coverage

| Run | Before phase 4b | After phase 4b |
| --- | --- | --- |
| `make coverage-check` (`-coverpkg=./...`) total | 72.4% | **72.1%** |

The 0.3-point difference comes from the same tests now exercising smaller,
split functions plus the new `connect`/`replState`/key-handler branches. The
70% gate still passes.

Every commit in the phase passes `go test ./... -race`, `go vet ./...`,
`golangci-lint run ./...`, `make golden`, and `make coverage-check`.

## Phase 5 — lint and architecture guards

- Date: 2026-12-09
- Branch: `refactor`
- Commits:
  - `0624931` `chore(lint): enforce function, complexity and import rules`
  - `6eb2516` `refactor: fix new lint findings`
  - `6151b38` `refactor(openai): split streamOnce`
  - `f6464e3` `refactor: shorten remaining long functions`
  - `3469bda` `refactor(tui): rename inline view file`
  - `0eac26c` `test(llm): cover error classification`
  - `3e8f313` `test(arch): file length guard`
- Scope: every production file; no behaviour change, no new module
  dependencies, and all five golden files still pass without `-update`.

### Coverage and size

| Item | Before phase 5 | After phase 5 |
| --- | --- | --- |
| `make coverage-check` (`-coverpkg=./...`) total | 72.1% | **72.3%** |
| `pkg/llm` (`-coverpkg=./pkg/llm`) | 36.2% | **100.0%** |
| Largest non-test file | `internal/config/config.go` 345 lines | `internal/config/config.go` 345 lines |
| Longest function | `internal/tool/readme.go` `write` 58 lines | `internal/tool/readme.go` `write` 58 lines |
| Files over 400 lines | several | none outside the two allowlisted tables |

The coverage gate in `make coverage-check` moved from 70% to 72%. The total is
72.3%; the small buffer keeps normal refactors from failing the gate.

### Lint config

`.golangci.yml` now enables `funlen` (60 lines / 40 statements), `gocyclo`
(15), `gocognit` (20), `nestif` (5), `revive` (exported, var-naming,
receiver-naming, indent-error-flow, early-return, unused-parameter), and
`depguard`. The depguard rules enforce the import boundaries documented in
`docs/CLEAN_ARCHITECTURE.md`:

- `pkg/llm` imports only the standard library.
- Provider adapters do not import each other.
- `internal/cli/theme` imports only the standard library and lipgloss.
- `internal/cli/render` stays pure (`os`, `os/exec`, `app`, `tui`, `cli` are
  denied).
- `internal/cli/app` does not import Cobra, Bubble Tea, or `tui`.
- `internal/cli/tui` does not import Cobra or the command package.

The only exceptions left are `_test.go` files (gosec, errcheck, and the
function-size/complexity linters) and the two data tables that are allowed to
exceed 60 lines:

| File | Linter | Reason |
| --- | --- | --- |
| `internal/cli/tui/phrases.go` | `funlen` | one row per mood and language |
| `internal/projectscan/frameworks.go` | `funlen` | one row per detected framework |

### What changed

- `internal/assistant` split into `service.go`, `turn.go`, `prepare.go`,
  `stream.go`, and `errors.go`; the streaming loop is now a `streamState` with
  one method per phase.
- `internal/config` split into `config.go`, `values.go`, and `normalize.go`.
- `internal/repository` split into `service.go`, `tree.go`, `listdir.go`,
  `grep.go`, and `paths.go`.
- `pkg/openai.streamOnce` split into SSE reading, event parsing, choice
  handling, and stream finalization. Recorded-SSE tests in
  `pkg/openai/test/stream_test.go` cover text plus usage, split tool-call
  deltas, and a mid-stream provider error.
- `pkg/openai.toMessages` split into `functionResponses`, `textMessage`,
  `toolCalls`, `marshalArgs`, and `applyReasoning`.
- `render.ToolLabel`, `app.Build`, and `root.newRootCmd` moved below 60 lines;
  `cmd/api` removed its unused test seam and split service construction.
- `internal/cli/tui/tui_view.go` was renamed to `view_inline.go` with no content
  change (`git mv`), so the file name matches the inline layout it renders.
- `internal/archtest/filelen_test.go` fails any non-test `.go` file over 400
  lines unless it is in the justified allowlist above.

### Golden snapshots

The five CLI goldens were not touched in this phase. Their SHA-256 hashes are
identical to the phase 4b values:

| File | SHA-256 |
| --- | --- |
| `format_tool_output.golden` | `245fa66abe68d838b0eeef96c9a733b9fcc28eeb8a6e6acf049eeb62ed5a2cfe` |
| `inline_permission.golden` | `84043ab93ba12658e38ba943151b9f04ffa5c1d6f3c3ccc07d01115dd2aa2193` |
| `inline_transcript.golden` | `3272a1203a8ab59b01e5ef3c4de27f82ef667be126362e9edeba1e2941d7a15b` |
| `split_permission.golden` | `94ef04edd9cbd26f358f9f34075ad3f8b2683003fd5bf3797eb9499db8137572` |
| `split_transcript.golden` | `8f5a5cbac86a832703abec1c300090f30361107c8a27752ee55048016e4595b8` |

### Gates that now apply

Every commit in the phase passes:

```sh
go test ./... -race
go vet ./...
golangci-lint run ./...
make golden
make coverage-check
```

`make lint` and `make coverage-check` are the same commands CI runs. The new
`internal/archtest` file-length test runs as part of `go test ./...`.

## Aturan yang sekarang ditegakkan

The refactor is now protected by five mechanical rules rather than convention:

1. **Lint** — `funlen`, `gocyclo`, `gocognit`, and `nestif` keep functions
   small and readable. `revive` catches missing or stale doc comments, bad
   receiver names, and unused parameters.
2. **Import boundaries** — `depguard` fails the build when `pkg/llm` gains a
   dependency, when a provider imports another provider, or when `theme`,
   `render`, `app`, or `tui` reach outside their allowed layer.
3. **File length** — `internal/archtest/filelen_test.go` fails any non-test
   file over 400 lines. Split by responsibility instead of growing a file.
4. **Golden output** — `make golden` must pass without `-update`. A deliberate
   rendering change needs `make golden-update` and a commit message that says
   why the snapshot changed.
5. **Coverage** — `make coverage-check` requires at least 72% total statement
   coverage and is part of the pre-commit routine.
