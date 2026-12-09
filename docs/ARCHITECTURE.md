# Architecture

## Overview

Koala memakai arsitektur client–server sederhana:

- **CLI** adalah klien tipis: mengambil input, menampilkan output streaming, meminta konfirmasi user.
- **Core API** (`cmd/api`) berisi semua logika: orkestrasi assistant, session, prompt, tool calling, dan integrasi provider LLM.

Di MVP, CLI dan API bisa berjalan dalam satu proses (CLI memanggil service secara langsung) atau terpisah (CLI → HTTP API). Desain service dibuat agnostik terhadap transport sehingga keduanya bisa didukung.

## High Level Diagram

```
┌──────────┐
│   CLI    │  cobra commands, REPL, renderer
└────┬─────┘
     │ HTTP / SSE (atau direct call)
     ▼
┌────────────────────┐
│ Assistant Service  │  orkestrasi percakapan & tool loop
└────┬──────────┬────┘
     │          │
     ▼          ▼
┌─────────┐  ┌─────────────┐
│ Session │  │   Prompt    │
└─────────┘  └─────────────┘
     │
     ▼
┌────────────────────┐
│  Provider adapters │  internal/provider → pkg/{gemini,openai,anthropic}
│  over pkg/llm      │  tipe & error netral, tanpa SDK di kontrak
└────┬───────────────┘
     │ function call
     ▼
┌────────────────────┐
│   Tool Executor    │  internal/tool
└────┬───────────────┘
     ▼
┌────────────────────┐
│ Git / File System  │  pkg/git, os
└────────────────────┘
```

## Components

| Komponen | Lokasi | Tanggung jawab |
|---|---|---|
| **Assistant** | `internal/assistant` | Menerima pesan user, membangun konteks, menjalankan loop LLM ↔ tool, menyimpan hasil ke session |
| **LLM contract** | `pkg/llm` | Tipe netral (`Role`, `Message`, `ChatRequest`, `StreamChunk`), error terklasifikasi, dan interface `Client`; hanya standard library |
| **Provider adapters** | `pkg/gemini`, `pkg/openai`, `pkg/anthropic` | Menerjemahkan `pkg/llm` ke wire/SDK masing-masing lewat `convert.go`; tidak saling import |
| **Provider factory** | `internal/provider` | `provider.New(ctx, cfg)` memilih adapter dari config dan menyediakan `Switch` yang bisa diganti saat runtime |
| **Tool** | `internal/tool` | Registry tools, validasi argumen, sandbox path, eksekusi, kebijakan konfirmasi |
| **Project scanner** | `internal/projectscan` | Deteksi deterministik fakta proyek (manifest, task, env, route, lisensi, aset, tree, README) untuk `readme_generate`; hanya stdlib dan `pkg/` netral |
| **Code inspector** | `internal/codeinspect` | Metrik file/fungsi, kompleksitas Go via AST, heuristik bahasa lain, duplikasi, dan temuan dengan saran; package murni tanpa impor internal |
| **Edit planner** | `internal/editplan` | Penerapan edit unik, unified diff, dan statistik; dipakai tool dan app untuk preview |
| **Check runner** | `internal/checkrun` | Memecah perintah config menjadi argv dan menolak sintaks shell/interpreter; dipakai config dan `run_checks` |
| **Repository** | `internal/repository` | Konteks repository: tree, file, git status/diff (fitur domain, bukan data-access layer) |
| **Prompt** | `internal/prompt` | Memuat dan merender template system prompt dari `prompts/` |
| **Session** | `internal/session` | Satu sesi aktif per repo: riwayat, lanjut, clear |
| **Git** | `pkg/git` | Wrapper perintah git (read, write, pull/push) dengan whitelist |
| **GitHub** | `pkg/gh` | Wrapper `gh` CLI dengan whitelist subcommand, timeout, error terklasifikasi, dan output JSON; tidak menyimpan token |
| **CLI** | `internal/cli` | Perintah Cobra dan alur CLI: root, auth/connect, picker, git, chat inline, settings |
| **App wiring** | `internal/cli/app` | Membangun `App`, turn git, commit message, welcome, preview, dan helper terminal; tidak tahu Cobra atau Bubble Tea |
| **TUI** | `internal/cli/tui` | Chat interaktif inline dan split, status bar, dialog izin, frasa status per fase, sidebar |
| **Split TUI** | `internal/cli/tui/view_split.go`, `layout.go`, `transcript.go` | Layout split: viewport percakapan, transcript yang di-wrap ulang, auto-scroll, kartu izin di viewport, output saat keluar |
| **Sidebar** | `internal/cli/tui/sidebar.go` | Panel BRANCH, PR, CHANGES, PLAN, CONTEXT; transisi rencana dari event tool |
| **Config** | `internal/config` | Memuat konfigurasi dari env, file, flag (viper) |
| **Logger** | `pkg/logger` | Structured logging (slog), redaksi secret |

## Tool Layer Patterns

- Setiap tool meng-embed `spec` (nama, deskripsi, konfirmasi, schema) dari
  `internal/tool/model.go`. Struct tool hanya mengimplementasikan `Run`, dan
  `NeedsConfirmation` bila konfirmasi bergantung pada argumen.
- Argumen didekode lewat `decodeArgs[T]` untuk tool strict, atau
  `decodeArgsLenient[T]` untuk tool yang sejak awal toleran terhadap argumen
  kosong/tidak valid. Perilaku per tool tidak berubah.
- `git_ops` memakai tabel `handlers()` yang memetakan action ke handler.
  Action tak dikenal mengembalikan error yang sama seperti switch sebelumnya.
  Implementasinya dipecah per area: diff, commit, branch, stash, inspect,
  format, dan policy.
- `readme_generate` adalah pembungkus tipis. Adapter `Source` di
  `internal/tool/readme_source.go` membaca repository sekali, lalu
  `projectscan.Scan` mengembalikan `Facts`. Tipe fakta tetap diekspor dari
  package `tool` sebagai alias agar API publik tidak berubah.
- `github_ops` memakai tabel `handlers()` per action dan hanya memanggil
  `pkg/gh`, yang menjalankan binary `gh` milik user di root repository. Merge,
  rerun, dan komentar mengimplementasikan `ExplicitApprover` supaya TUI tetap
  meminta konfirmasi meski mode izin sudah `allow all`.
- `workflow_generate` memakai fakta `projectscan` lalu template di
  `prompts/workflows/*.yml`; hasilnya divalidasi dengan `yaml.v3` sebelum
  ditulis, dan file yang sudah ada hanya diganti dengan `overwrite: true`.
- `code_inspect` memakai `internal/codeinspect`. Go memakai `go/parser` dan
  `go/ast` untuk fungsi, method, kompleksitas siklomatik, nesting, parameter,
  dan doc comment; bahasa lain memakai heuristik yang ditandai `approx`.
  Duplikasi dihitung dari baris ternormalisasi (trim, komentar dibuang,
  literal disamakan) dan rolling hash.
- `edit_file` dan `apply_changes` berbagi `changeRunner`: semua operasi
  divalidasi di memori lebih dulu, ditulis atomik lewat `repository.Service`,
  dan disnapshot untuk rollback. `apply_changes` menerima `rollback: <token>`
  dan tidak pernah menulis sebagian. Rename memakai `git mv`.
- `docs_generate` memakai `changeRunner` yang sama dengan guard khusus:
  perubahan Go dibandingkan setelah di-parse tanpa komentar, perubahan bahasa
  lain dibandingkan tanpa baris komentar, dan hanya `.md` di `docs/` atau
  README yang boleh dibuat.
- `run_checks` hanya menerima perintah dari config `checks`, dipecah oleh
  `internal/checkrun` menjadi argv tanpa `sh -c`, dijalankan di root repo
  dengan environment warisan, dan output dipotong ke 200 baris terakhir.
- `github_ops pr_create` menolak head yang sama dengan base atau branch
  terlindungi dan mengembalikan nama branch `<type>/<slug>` deterministik dari
  conventional commit dominan, status commit lokal/perubahan belum di-commit,
  dan langkah yang disarankan tanpa menjalankannya.

## Provider Layer Patterns

- `pkg/llm` adalah kontrak netral: hanya standard library, tanpa SDK provider.
  Semua service (`internal/assistant`, `internal/tool`, `internal/cli`) memakai
  tipe ini, bukan tipe SDK.
- `pkg/gemini`, `pkg/openai`, dan `pkg/anthropic` adalah adapter. Masing-masing
  punya `convert.go` yang menerjemahkan `pkg/llm.*` ke format wire/SDK dan
  sebaliknya; request body harus tetap identik (dijaga golden test per provider).
- Adapter tidak boleh saling import. `pkg/llm/test/imports_test.go` menegakkan
  aturan ini dan memastikan `pkg/llm` tetap stdlib-only.
- `internal/provider.New(ctx, cfg)` adalah satu-satunya tempat memilih adapter.
  `provider.Switch` membungkus `llm.Client` agar bisa diganti tanpa me-restart.
- `llm.RoleAssistant` sengaja bernilai `"model"` untuk kompatibilitas wire dan
  history lama; role yang disimpan di SQLite tetap `"assistant"`.

## Request Flow

Alur chat tanpa tool:

```
User
 ↓  ketik pesan
CLI
 ↓  POST /v1/session/messages (stream)
Assistant Handler
 ↓  validasi DTO
Assistant Service
 ↓  load session + render system prompt
Provider Adapter (pkg/llm.Client)
 ↓  stream tokens
Assistant Service
 ↓  simpan pesan user & assistant
CLI
 ↓  render token per token
User
```

## Tool Calling Flow

```
User
 ↓
CLI
 ↓
Assistant
 ↓  kirim pesan + deklarasi tools ke llm.Client
Provider
 ↓  respons: tool call {name, args}
Tool Executor
 ↓  validasi args, cek sandbox, (konfirmasi user jika write)
Git / File System
 ↓  hasil
Tool Executor
 ↓  functionResponse
Provider
 ↓  (bisa memanggil tool lagi → ulangi loop)
Response
 ↓
User
```

Aturan loop:

- Maksimum iterasi tool per pesan: **10** (configurable) untuk mencegah infinite loop.
- Setiap tool punya timeout (default 10 detik).
- Output tool dipotong bila melebihi batas (default 32 KB) agar tidak menghabiskan context window.
- Tool yang bersifat destruktif (`write_file`, `git_commit`, `git_push`, `git_pull`, dst.) mengembalikan status `pending_confirmation` ke CLI; eksekusi baru dilakukan setelah user menyetujui.
- Semua tool call dan hasilnya disimpan di session agar bisa diaudit.

## Data Storage

- MVP: SQLite (file lokal di `~/.koala/koala.db`), migrasi di folder `migrations/`.
- Tabel utama: `sessions`, `messages`, `tool_calls`.

## Error Handling

| Sumber | Strategi |
|---|---|
| Provider 429 / 5xx | Retry exponential backoff (maks `llm.max_retries`, default 3x) |
| Provider 4xx lain | Kembalikan error ke user dengan pesan jelas |
| Tool error | Dikirim ke provider sebagai tool result berisi error, agar model bisa memperbaiki |
| Path di luar sandbox | Ditolak, dicatat di log level warn |
| Timeout | Context cancellation dipropagasi ke semua layer |

## Future Architecture

- **Provider abstraction**: sudah ada (`pkg/llm` + adapter); provider baru cukup menambah package adapter dan entri config.
- **Vector index**: embedding repository untuk semantic search.
- **Agent layer**: planner/coder/reviewer di atas assistant service.
- **Plugin tools**: tools eksternal via MCP atau binary plugin.
- **Multi-client**: IDE extension dan web UI memakai API yang sama.

```
Clients (CLI, IDE, Web)
        ↓
     API Gateway
        ↓
   Agent Orchestrator
        ↓
 ┌──────┼──────────┐
 ▼      ▼          ▼
LLM   Tools     Memory/Vector
Providers  Plugins
```
