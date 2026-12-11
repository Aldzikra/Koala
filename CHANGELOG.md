# Changelog

All notable changes to Koala are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- An action journal, the `undo` tool, `/undo`, `/redo` and `koala undo`.
- Pull request review: the `pr_review` tool, `/review`, inline comments checked
  against the diff, and a submit card that is always shown (`review.signature`).
- A sidebar notice when pull requests are waiting for your review.
- Conflict resolution: the `conflict_resolve` tool, `/resolve`, and a CONFLICT
  sidebar section with a status bar segment.
- `/undo` can restore a file to its conflicted state.
- File writing tools refuse a conflicted file in every permission mode.

### Changed

- The sidebar CONTEXT section shows `undo N · /undo` instead of `backups N`.

### Fixed

- The plain chat no longer skips the confirmation of merges and comments after
  "allow all".

## [1.3.0] - 2026-12-10

### Added

- Live file status: the sidebar and status bar follow the working tree and the
  Git index, with editor-style letters (`ui.watch*`).
- Pull requests and GitHub Actions through `gh` (`github_ops`, `/pr`,
  `/checks`).
- `workflow_generate` and `/ci`, with an optional `security` job.
- `code_inspect`, `edit_file`, `apply_changes`, `run_checks` and
  `docs_generate`, with `/refactor` and `/docs`.
- A suggested feature branch when a pull request would start from a protected
  branch.
- `security_check`, `/security`, `koala security`, a pre-commit hook, and a
  security reminder in the TUI.
- `branch_cleanup`, `branch_cleanup_all` and `/cleanup` for branches whose
  pull request is merged.

### Changed

- The sidebar order is SECURITY, BRANCH, CHANGES, PR, PLAN, CONTEXT.
- `pr_merge` with `delete_branch` deletes through the same verified path as
  `branch_cleanup`.

### Security

- A guard blocks adding, committing, opening a pull request or creating a file
  while a secret would be exposed. No permission mode skips it; only
  `security.allow_paths` does.
- Secret redaction covers more GitHub, Slack and Stripe tokens, JWTs and URLs
  with a password.

## [1.2.0] - 2026-12-09

This release is an internal refactor. User-facing behaviour, CLI output, API
responses, and stored sessions are unchanged; the TUI golden transcripts are
byte-identical to 1.1.0.

### Added

- Provider-neutral `pkg/llm` contract (`Message`, `ToolCall`, `Schema`,
  `StreamChunk`, `Error`, `Client`) with Gemini, OpenAI-compatible, and
  Anthropic adapters built on top of it.
- `internal/provider` factory and a runtime provider switch, so the active
  provider can change without restarting Koala.
- Enforced lint and architecture rules: function length, cyclomatic and
  cognitive complexity, nesting, `revive` doc/parameter checks, and `depguard`
  import boundaries.
- `internal/archtest` 400-line file guard with a small justified allowlist for
  data tables.
- `docs/CONTRIBUTING.md` and extension guides for adding a tool, a provider,
  and a tool-output formatter.

### Changed

- Shared LLM settings moved from `gemini.*` to `llm.*`, with `KOALA_LLM_*`
  environment variables. The old `gemini.*` keys and `KOALA_GEMINI_*` variables
  still work as fallbacks and print one deprecation warning per process.
- Internal packages split by responsibility: `projectscan` out of the tool
  package, provider adapters out of the old `internal/llm`, and focused files
  for assistant streaming, config values, repository reads, and CLI
  theme/render/app/TUI.
- `make coverage-check` now requires at least 72% total statement coverage.

### Fixed

- `pkg/llm` error classification is now fully covered, including rate limits,
  timeouts, cancellation, and wrapped provider errors.

## [1.1.0] - 2026-12-07

### Added

- Night Fur palette and eucalyptus canopy redesign.
- Contextual status phrases with `ui.status_lang` (`en`, `id`, `mix`).
- Split layout with a sidebar for branch, changes, plan, and context.
- `/copy` command.
- Markdown tables and styling in the transcript.
- Per-tool output colouring by activity category.
- `readme_generate` tool.
- Bright tool palette plus git-orange accents and vivid diff colours.

### Changed

- Split layout uses rounded message cards and rim borders without background
  fills.
- Logo, wordmark, and demo assets recoloured to match the Night Fur palette.

### Fixed

- `git_ops` behaviour and tool schema aligned with the documented spec.

[1.3.0]: https://github.com/aldzikra/koala/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/aldzikra/koala/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/aldzikra/koala/compare/v1.0.0...v1.1.0
