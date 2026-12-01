# Koala — Product Requirements Document

## Overview

Koala adalah AI Git Assistant berbasis CLI untuk workflow Git: memahami perubahan, menulis commit message, commit, branch, stash, pull, dan push. Koala bisa memakai beberapa provider AI. Untuk saat ini fokusnya Git; kemampuan coding yang lebih luas menyusul.

Koala terdiri dari dua bagian:

- **Core service (Go)**: HTTP API (`cmd/api`) yang menjalankan logika assistant, tool calling, session, dan integrasi Gemini.
- **CLI client**: antarmuka utama developer untuk berinteraksi dengan core service dari terminal.

Pemisahan ini membuat core bisa dipakai oleh klien lain di masa depan (IDE extension, web UI) tanpa menulis ulang logika.

## Problem

- Developer menghabiskan banyak waktu memahami codebase yang besar atau asing.
- Assistant AI umum (chat web) tidak punya konteks repository: developer harus copy-paste file secara manual.
- Tool yang ada sering terkunci ke satu vendor, mahal, atau tidak bisa dikustomisasi (prompt, tools, provider).
- Workflow Git (menulis commit message, review diff) masih repetitif dan manual.

## Goals

1. Developer bisa chat dengan Gemini langsung dari terminal dengan respons streaming.
2. Assistant memahami konteks repository (struktur folder, isi file, status Git) tanpa copy-paste.
3. Assistant bisa memanggil tools (baca file, tulis file, list dir, grep) secara aman dan terkontrol.
4. Percakapan tersimpan per session sehingga bisa dilanjutkan.
5. Arsitektur modular sehingga provider LLM dan tools baru mudah ditambahkan.

## Non Goals

- Bukan IDE atau editor kode.
- Bukan pengganti CI/CD atau code review manusia.
- Tidak mendukung multi-agent orchestration di v1.
- Tidak mendukung provider selain Gemini di v1 (tapi desain harus memungkinkannya).
- Tidak ada GUI/web UI di v1.

## Target Users

| Persona | Kebutuhan |
|---|---|
| Backend/Fullstack Developer | Memahami codebase, generate kode, menulis commit message |
| Developer baru di tim (onboarding) | Bertanya "bagaimana modul X bekerja?" |
| Maintainer open source | Review diff dan PR dengan cepat |
| Developer yang suka terminal | Workflow tanpa keluar dari CLI |

## Features

### Chat
- Chat interaktif (REPL) dan one-shot (`koala "pertanyaan"`).
- Streaming respons token demi token.
- System prompt yang bisa dikonfigurasi dari folder `prompts/`.

### Repository Context
- Membaca tree repository (dengan menghormati `.gitignore`).
- Menyertakan file tertentu ke konteks secara eksplisit.
- Menyertakan `git status` dan `git diff` sebagai konteks.

### Tool Calling
- Gemini bisa memanggil tools: `read_file`, `write_file`, `list_dir`, `grep`.
- Tools yang mengubah file (write) membutuhkan konfirmasi user.
- Semua akses file dibatasi ke root repository (sandbox path).

### Git Integration
- Read: status, diff, log, branch list.
- Write: add, commit, branch create/switch, stash, pull, push.
- Generate commit message dari staged diff.
- Semua operasi Git tulis butuh konfirmasi user; force push dan rebase tidak didukung di v1.
- Bisa dipanggil langsung (`koala commit`, `koala push`) atau oleh AI sebagai tool.
- Review diff (post-MVP).

### Session Memory
- Satu sesi aktif per repository, seperti Claude Code dan opencode: tanpa session ID, tanpa daftar sesi.
- Riwayat disimpan otomatis; `koala --continue` melanjutkan sesi terakhir.
- `/clear` memulai sesi baru (riwayat lama diarsipkan).

## User Flow

### Flow 1 — Chat biasa
1. User menjalankan `koala` (atau `koala --continue`).
2. CLI memulai sesi baru (atau melanjutkan sesi terakhir repo ini).
3. User mengetik pertanyaan.
4. Respons Gemini di-stream ke terminal.
5. Pesan disimpan ke session.

### Flow 2 — Bertanya tentang repository
1. User menjalankan `koala` di dalam folder repository.
2. User bertanya: "Jelaskan bagaimana auth bekerja di project ini."
3. Gemini memanggil `list_dir` lalu `grep "auth"` lalu `read_file`.
4. Tool executor menjalankan tools dan mengembalikan hasil ke Gemini.
5. Gemini menyusun jawaban final dan di-stream ke user.

### Flow 3 — Commit message
1. User melakukan `git add`.
2. User menjalankan `koala commit`.
3. Assistant membaca staged diff dan membuat commit message.
4. User menyetujui, mengedit, atau membatalkan.

### Flow 4 — Sync dengan remote
1. User mengetik "push perubahan ini ke branch baru feat/refresh" (atau `koala push`).
2. Assistant memanggil `git_branch`, `git_commit`, lalu `git_push`.
3. Setiap operasi tulis menampilkan ringkasan dan meminta konfirmasi.
4. Jika `pull` menghasilkan konflik, Koala berhenti dan menampilkan file yang konflik; tidak ada resolve otomatis di v1.

## Functional Requirements

| ID | Requirement | Prioritas |
|---|---|---|
| FR-01 | Sistem dapat mengirim pesan ke Gemini dan menerima respons | Must |
| FR-02 | Sistem mendukung streaming respons | Must |
| FR-03 | Konfigurasi API key, model, dan parameter via env/config file | Must |
| FR-04 | Sistem menyimpan satu sesi aktif per repo dan bisa melanjutkannya | Must |
| FR-05 | Sistem dapat membaca struktur dan isi file repository | Should |
| FR-06 | Sistem mendukung function calling Gemini untuk tools | Should |
| FR-07 | Tool tulis file membutuhkan konfirmasi user | Should |
| FR-08 | Sistem dapat membaca git status, diff, log | Should |
| FR-09 | Sistem dapat generate commit message | Must |
| FR-11 | Sistem dapat add, commit, branch, switch, stash | Must |
| FR-12 | Sistem dapat pull dan push ke remote | Must |
| FR-13 | Operasi Git tulis membutuhkan konfirmasi; force push ditolak | Must |
| FR-10 | Sistem dapat melakukan review diff | Won't (v1) |

## Non Functional Requirements

- **Keamanan**: API key tidak pernah di-log. Tools tidak boleh mengakses path di luar root repository. Perintah shell arbitrer tidak diizinkan di v1; Git hanya lewat subcommand yang di-whitelist. Kredensial Git memakai konfigurasi user (SSH agent / credential helper), Koala tidak menyimpannya.
- **Performa**: First token muncul < 2 detik (tergantung Gemini). Overhead internal < 100 ms per request.
- **Reliabilitas**: Retry dengan exponential backoff untuk error 429/5xx dari Gemini. Timeout terkonfigurasi.
- **Observability**: Structured logging (JSON) dengan request ID.
- **Portabilitas**: Single binary untuk Linux, macOS, Windows.
- **Maintainability**: Coverage unit test ≥ 70% untuk layer service.
- **Extensibility**: Provider LLM diakses lewat interface, sehingga provider lain bisa ditambahkan tanpa mengubah service.

## Success Metrics

| Metrik | Target v1 |
|---|---|
| Waktu dari install sampai chat pertama | < 5 menit |
| Rasio tool call berhasil | ≥ 95% |
| Crash rate per session | < 1% |
| Test coverage service layer | ≥ 70% |
| Dipakai harian oleh developer internal | ≥ 5 orang |

## Future Vision

- Multi-provider (OpenAI, Anthropic, model lokal via Ollama).
- Code review otomatis untuk PR (GitHub/GitLab integration).
- Refactor multi-file dengan preview diff.
- Semantic search dengan embedding (vector index repository).
- IDE extension (VS Code, JetBrains) yang memakai API yang sama.
- Multi-agent (planner, coder, reviewer).
- Plugin system untuk tools custom.
