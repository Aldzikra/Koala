# Tasks

Backlog dikelompokkan per area. Label milestone: `[M1]`–`[M5]`.

## Project Setup
- [x] [M1] init go module (`go mod init`)
- [x] [M1] struktur folder sesuai CLEAN_ARCHITECTURE.md
- [x] [M1] cobra (root command)
- [x] [M1] viper (config loader)
- [x] [M1] env & `.env.example`
- [x] [M1] `.gitignore`
- [x] [M1] Makefile (build, test, lint, run)
- [x] [M1] golangci-lint config
- [x] [M1] CI (GitHub Actions: lint + test)

## Config
- [x] [M1] struct config (Gemini, HTTP, DB, log, repo root)
- [x] [M1] prioritas: flag > env > file > default
- [x] [M1] validasi config saat startup

## Logger & Middleware
- [x] [M1] `pkg/logger` berbasis slog (JSON)
- [x] [M1] redaksi API key di log
- [x] [M1] middleware: request ID, logging, recovery
- [x] [M1] `pkg/response` format respons standar

## Gemini
- [x] [M1] client
- [x] [M1] chat
- [x] [M1] stream
- [x] [M1] error handling & mapping error
- [x] [M1] retry exponential backoff (429/5xx)
- [x] [M3] function calling (deklarasi tools, parse functionCall)

## Assistant
- [x] [M1] model
- [x] [M1] dto
- [x] [M1] service
- [x] [M1] handler
- [x] [M1] routes (SSE streaming)
- [x] [M3] tool loop (maks iterasi, timeout)

## Session
- [x] [M2] migration `sessions` (repo_root, status active/archived), `messages`, `tool_calls`
- [x] [M2] repository (SQLite)
- [x] [M2] service (current per repo, append, history, clear/archive)
- [x] [M2] handler & routes
- [x] [M2] `--continue` memuat sesi terakhir

## Prompt
- [x] [M2] loader template dari `prompts/`
- [x] [M2] system prompt default
- [x] [M2] variabel template (repo name, tree, tanggal)

## Tool
- [x] [M3] interface `Tool` & registry
- [x] [M3] sandbox path (tolak path di luar repo root)
- [x] [M3] read file
- [x] [M3] write file (dengan konfirmasi)
- [x] [M3] list dir
- [x] [M3] grep
- [x] [M3] truncation output

## Repository Context
- [x] [M2] tree (hormati `.gitignore`)
- [x] [M2] read file sebagai konteks
- [x] [M4] git status
- [x] [M4] git diff
- [x] [M4] git log

## Git
- [x] [M4] `pkg/git` wrapper (exec git, whitelist subcommand)
- [x] [M4] add / restore --staged
- [x] [M4] commit
- [x] [M4] push
- [x] [M4] pull
- [x] [M4] branch list / create / switch
- [x] [M4] stash push / pop
- [x] [M4] fetch / pull (deteksi konflik)
- [x] [M4] push (set upstream, tolak --force)
- [x] [M4] mapping error auth remote & non-fast-forward
- [x] [M4] git tools untuk AI + konfirmasi operasi tulis
- [x] [M4] generate commit message dari staged diff
- [x] [M4] konfirmasi/edit commit message
- [x] [M4] integration test dengan bare repo lokal sebagai remote

## CLI
- [x] [M1] `koala` (REPL) & `koala "pesan"` (one-shot)
- [x] [M1] config (get/set/show)
- [x] [M1] version
- [x] [M2] `--continue` & `/clear`
- [x] [M3] prompt konfirmasi tool
- [x] [M4] commit
- [x] [M4] push
- [x] [M4] pull

## Testing
- [x] [M1] unit test Gemini client (mock HTTP)
- [x] [M1] unit test assistant service (mock provider)
- [x] [M2] unit test session repository (SQLite in-memory)
- [x] [M3] unit test tool sandbox & tools
- [x] [M5] integration test end-to-end
- [x] [M5] coverage ≥ 70% service layer

## Release
- [ ] [M5] goreleaser multi-platform
- [x] [M5] README & quickstart
- [x] [M5] lengkapi API.md
- [ ] [M5] tag v1.0.0
