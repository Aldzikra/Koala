# MVP Scope

Dokumen ini menjaga agar MVP tidak mengalami scope creep. Fitur di luar daftar ✅ **tidak dikerjakan** sebelum v1 rilis, kecuali disetujui dan dokumen ini diperbarui.

## In Scope (MVP)

| Fitur | Status |
|---|---|
| Chat dengan Gemini | ✅ |
| CLI (chat, config, version) | ✅ |
| Streaming respons | ✅ |
| Config (env, file, flag) | ✅ |
| Satu sesi per repo (`--continue`, `/clear`) | ✅ |
| Repository context (tree, read file) | ✅ |
| Tool calling (read, write, list, grep) | ✅ |
| Git read (status, diff, log, branch) | ✅ |
| Git write (add, commit, branch, switch, stash) | ✅ |
| Git remote (pull, push, fetch) | ✅ |
| Generate commit message | ✅ |
| Multi provider LLM (Gemini, OpenAI-compatible, Anthropic) | ✅ |

## Out of Scope (Post-MVP)

| Fitur | Status |
|---|---|
| Git review | ❌ |
| Force push, rebase, merge conflict resolution | ❌ |
| Banyak sesi paralel / daftar sesi | ❌ |
| Refactor multi-file | ❌ |
| PR review (GitHub/GitLab) | ❌ |
| Multi agent | ❌ |
| Semantic search / embedding | ❌ |
| Eksekusi shell command arbitrer | ❌ |
| Web UI / IDE extension | ❌ |
| Autentikasi multi-user | ❌ |

## Milestones

### Milestone 1 — Chat
**Tujuan:** chat dengan Gemini berjalan end-to-end dari terminal.
- Project setup (go module, cobra, viper, logger)
- Gemini client (chat + stream + error handling)
- Assistant service & handler
- Command `koala` (REPL), `config`, `version`

**Definition of Done:** `koala "halo"` menghasilkan respons streaming.

### Milestone 2 — Context
**Tujuan:** assistant mengingat percakapan dan memahami repository.
- Satu sesi per repo (SQLite + migrations), `--continue`, `/clear`
- Prompt templates dari `prompts/`
- Repository tree & read file sebagai konteks

**Definition of Done:** user bisa melanjutkan session dan bertanya tentang struktur repo.

### Milestone 3 — Tool Calling
**Tujuan:** Gemini bisa memanggil tools secara otonom dan aman.
- Tool registry & executor
- Tools: `read_file`, `write_file`, `list_dir`, `grep`
- Sandbox path & konfirmasi write
- Batas iterasi, timeout, truncation output

**Definition of Done:** pertanyaan "di mana fungsi X?" dijawab dengan tool call otomatis.

### Milestone 4 — Git
**Tujuan:** workflow Git lengkap dari Koala, dari baca sampai push.
- `pkg/git`: status, diff, log, add, commit, branch, switch, stash, fetch, pull, push
- Git tools untuk AI (`git_status`, `git_diff`, `git_commit`, `git_push`, …)
- Konfirmasi untuk setiap operasi tulis; whitelist subcommand; tolak `--force`
- Deteksi konflik pull dan error auth remote dengan pesan yang jelas
- Command `commit`, `push`, `pull`

**Definition of Done:** dari satu sesi, user bisa membuat branch, commit dengan message hasil AI, push ke remote, dan pull perubahan, semuanya dengan konfirmasi.

### Milestone 5 — Release v1
**Tujuan:** siap dipakai developer lain.
- Unit & integration test (coverage service ≥ 70%)
- Build multi-platform (goreleaser)
- README, contoh config, dokumentasi API
- Tag `v1.0.0`

**Definition of Done:** binary tersedia untuk Linux/macOS/Windows dan bisa diinstall < 5 menit.
