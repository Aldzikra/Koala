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
- [ ] [M3] function calling (deklarasi tools, parse functionCall)

## Assistant
- [x] [M1] model
- [x] [M1] dto
- [x] [M1] service
- [x] [M1] handler
- [x] [M1] routes (SSE streaming)
- [ ] [M3] tool loop (maks iterasi, timeout)

## Session
- [ ] [M2] migration `sessions` (repo_root, status active/archived), `messages`, `tool_calls`
- [ ] [M2] repository (SQLite)
- [ ] [M2] service (current per repo, append, history, clear/archive)
- [ ] [M2] handler & routes
- [ ] [M2] `--continue` memuat sesi terakhir

## Prompt
- [ ] [M2] loader template dari `prompts/`
- [ ] [M2] system prompt default
- [ ] [M2] variabel template (repo name, tree, tanggal)

## Tool
- [ ] [M3] interface `Tool` & registry
- [ ] [M3] sandbox path (tolak path di luar repo root)
- [ ] [M3] read file
- [ ] [M3] write file (dengan konfirmasi)
- [ ] [M3] list dir
- [ ] [M3] grep
- [ ] [M3] truncation output

## Repository Context
- [ ] [M2] tree (hormati `.gitignore`)
- [ ] [M2] read file sebagai konteks
- [ ] [M4] git status
- [ ] [M4] git diff
- [ ] [M4] git log

## Git
- [ ] [M4] `pkg/git` wrapper (exec git, whitelist subcommand)
- [ ] [M4] add / restore --staged
- [ ] [M4] commit
- [ ] [M4] push
- [ ] [M4] pull
- [ ] [M4] branch list / create / switch
- [ ] [M4] stash push / pop
- [ ] [M4] fetch / pull (deteksi konflik)
- [ ] [M4] push (set upstream, tolak --force)
- [ ] [M4] mapping error auth remote & non-fast-forward
- [ ] [M4] git tools untuk AI + konfirmasi operasi tulis
- [ ] [M4] generate commit message dari staged diff
- [ ] [M4] konfirmasi/edit commit message
- [ ] [M4] integration test dengan bare repo lokal sebagai remote

## CLI
- [x] [M1] `koala` (REPL) & `koala "pesan"` (one-shot)
- [x] [M1] config (get/set/show)
- [x] [M1] version
- [ ] [M2] `--continue` & `/clear`
- [ ] [M3] prompt konfirmasi tool
- [ ] [M4] commit
- [ ] [M4] push
- [ ] [M4] pull

## Testing
- [x] [M1] unit test Gemini client (mock HTTP)
- [x] [M1] unit test assistant service (mock provider)
- [ ] [M2] unit test session repository (SQLite in-memory)
- [ ] [M3] unit test tool sandbox & tools
- [ ] [M5] integration test end-to-end
- [ ] [M5] coverage ≥ 70% service layer

## Release
- [ ] [M5] goreleaser multi-platform
- [ ] [M5] README & quickstart
- [ ] [M5] lengkapi API.md
- [ ] [M5] tag v1.0.0
