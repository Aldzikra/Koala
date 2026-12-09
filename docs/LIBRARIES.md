# Libraries

Daftar dependency Koala beserta alasan pemilihannya. Prinsip: **pakai standard library dulu**, tambah library hanya jika menghemat banyak kode atau mengurangi risiko.

Versi tidak dikunci di dokumen ini; gunakan versi stabil terbaru saat `go get`, lalu `go.mod` / `go.sum` menjadi sumber kebenaran.

## Ringkasan

| Area | Library | Import path | Milestone |
|---|---|---|---|
| Go | Go 1.23+ | — | M1 |
| LLM | Kontrak netral | `pkg/llm` (stdlib) | M1 |
| LLM | Google Gen AI SDK | `google.golang.org/genai` | M1 |
| LLM | Anthropic SDK | `github.com/anthropics/anthropic-sdk-go/v2` | v1 |
| LLM | API kompatibel OpenAI | `net/http` (stdlib), `pkg/openai` | v1 |
| CLI | Cobra | `github.com/spf13/cobra` | M1 |
| Config | Viper | `github.com/spf13/viper` | M1 |
| Env | godotenv | `github.com/joho/godotenv` | M1 |
| HTTP framework | Gin | `github.com/gin-gonic/gin` | M1 |
| Logging | slog | `log/slog` (stdlib) | M1 |
| Validasi | validator | `github.com/go-playground/validator/v10` | M1 |
| TUI / REPL | Bubble Tea | `github.com/charmbracelet/bubbletea` | M1 |
| Styling terminal | Lip Gloss | `github.com/charmbracelet/lipgloss` | M1 |
| Komponen TUI | Bubbles | `github.com/charmbracelet/bubbles` | M1 |
| Markdown di terminal | Glamour | `github.com/charmbracelet/glamour` | M1 |
| Database | SQLite (pure Go) | `modernc.org/sqlite` | M2 |
| Migration | golang-migrate | `github.com/golang-migrate/migrate/v4` | M2 |
| ID | ULID | `github.com/oklog/ulid/v2` | M2 |
| Template prompt | text/template | `text/template` (stdlib) | M2 |
| .gitignore | go-gitignore | `github.com/sabhiram/go-gitignore` | M2 |
| Diff preview | go-diff | `github.com/sergi/go-diff` | M3 |
| JSON Schema tools | jsonschema | `github.com/invopop/jsonschema` | M3 |
| Git | git CLI via `os/exec` | `os/exec` (stdlib) | M4 |
| Retry | backoff | `github.com/cenkalti/backoff/v4` | M1 |
| Testing | testify | `github.com/stretchr/testify` | M1 |
| Mock | mockery | `github.com/vektra/mockery` (tool) | M1 |
| Lint | golangci-lint | tool | M1 |
| Release | GoReleaser | tool | M5 |

## Detail & Alasan

### LLM — `pkg/llm` + adapter provider

`pkg/llm` adalah kontrak netral (tipe pesan, tool declaration, request/response,
error, dan interface `Client`) yang hanya memakai standard library. Semua
service bergantung pada kontrak ini, bukan pada SDK provider.

Setiap provider adalah adapter tipis di atas kontrak tersebut:

- `pkg/gemini` — `google.golang.org/genai`. SDK resmi Google untuk Gemini
  (Google AI Studio & Vertex AI). Mendukung chat, streaming, dan function
  calling. SDK lama `github.com/google/generative-ai-go` sudah tidak
  direkomendasikan, jangan dipakai.
- `pkg/openai` — `net/http` untuk server dengan API chat kompatibel OpenAI.
- `pkg/anthropic` — `github.com/anthropics/anthropic-sdk-go/v2`.

Adapter tidak boleh saling import, dan `pkg/llm` tidak boleh import SDK
provider. Aturan ini ditegakkan oleh `pkg/llm/test/imports_test.go`. Pemilihan
adapter hanya terjadi di `internal/provider`.

### CLI — Cobra + Viper
Standar de-facto CLI Go (dipakai kubectl, gh, hugo). Cobra untuk command & flag (`koala`, `koala commit`, `koala push`), Viper untuk konfigurasi berlapis: flag > env > file (`~/.koala/config.yaml`) > default. godotenv hanya untuk development (`.env`).

### TUI — Bubble Tea, Lip Gloss, Bubbles, Glamour
Dibutuhkan untuk desain CLI (streaming token, spinner, kotak konfirmasi, input REPL).
- **Bubble Tea**: arsitektur Elm (model–update–view), cocok untuk REPL dengan state.
- **Lip Gloss**: warna & border sesuai palet brand (brass `#F2A33A`, teal `#5EC4B6`).
- **Bubbles**: textinput, spinner, viewport.
- **Glamour**: render jawaban markdown dari Gemini.

Alternatif lebih ringan bila TUI terasa berlebihan: `github.com/fatih/color` + `bufio` biasa.

### HTTP — Gin
Framework HTTP paling populer di Go, familiar bagi tim, dokumentasi dan contoh melimpah. Menyediakan routing grup (`/v1`), binding + validasi JSON (memakai go-playground/validator di balik layar), middleware `gin.Recovery()`, dan SSE bawaan lewat `c.SSEvent()` + `c.Stream()`.

Aturan pemakaian agar tetap clean:
- `*gin.Context` **hanya** di `handler.go`, `routes.go`, dan `pkg/middleware`. Service menerima `c.Request.Context()` (`context.Context`), bukan `*gin.Context`.
- Jalankan dengan `gin.SetMode(gin.ReleaseMode)` di produksi; pakai `gin.New()` + middleware sendiri (request ID, slog logger, recovery), bukan `gin.Default()`, agar log tetap lewat `slog`.
- Format respons tetap lewat `pkg/response` (`response.OK(c, data)`, `response.Error(c, err)`).

### Logging — `log/slog`
Structured logging bawaan Go 1.21+. Tidak perlu zap/zerolog untuk skala ini. Redaksi API key lewat `slog.HandlerOptions.ReplaceAttr`.

### Validasi — go-playground/validator
Validasi DTO via struct tag (`validate:"required"`). Dipakai di `pkg/validator`.

### Database — modernc.org/sqlite + golang-migrate
- **modernc.org/sqlite**: SQLite pure Go, **tanpa CGO**, sehingga cross-compile dengan GoReleaser tetap mudah. (Alternatif `mattn/go-sqlite3` butuh CGO.)
- **golang-migrate**: menjalankan file di `migrations/`. Embed migration ke binary dengan `embed`.
- Query memakai `database/sql` langsung; ORM tidak diperlukan untuk 3 tabel.

### ID — ULID
ID yang bisa diurutkan berdasarkan waktu (`msg_01H…`), cocok untuk pesan dan tool call.

### Repository context — go-gitignore
Menghormati `.gitignore` saat membuat tree dan `grep`, agar `node_modules/`, `vendor/` tidak masuk konteks.

### Tools — go-diff, jsonschema
- **go-diff**: membuat preview diff di kotak konfirmasi `write_file`.
- **invopop/jsonschema**: generate schema parameter tool dari struct Go untuk deklarasi function calling Gemini.
- `grep` ditulis sendiri dengan `regexp` + `filepath.WalkDir` (stdlib). Opsional memanggil `rg` jika tersedia.

### Git — git CLI via `os/exec`
Dipilih dibanding `go-git` karena:
- Push/pull harus memakai kredensial user yang sudah ada (SSH agent, credential helper, `~/.gitconfig`). go-git tidak membaca credential helper secara otomatis.
- Perilaku identik dengan git yang dipakai user sehari-hari (hooks, config, signing).
- Implementasi: whitelist subcommand, argumen sebagai slice (bukan string shell), tolak `--force`, `GIT_TERMINAL_PROMPT=0` agar tidak hang menunggu password.

Konsekuensi: `git` wajib ter-install. Dicek saat startup dengan pesan error yang jelas.

### Retry — cenkalti/backoff
Exponential backoff untuk error 429/5xx dari Gemini dan error jaringan saat push/pull.

### Testing — testify + mockery
- **testify**: `assert`, `require`, `suite`.
- **mockery**: generate mock dari interface (`LLMProvider`, `ToolExecutor`, `SessionStore`).
- `net/http/httptest` untuk mock API Gemini dan test handler.
- Integration test Git memakai bare repo lokal (`git init --bare`) sebagai remote.

### Tooling
- **golangci-lint**: lint di CI.
- **GoReleaser**: build binary Linux/macOS/Windows (Homebrew tap menyusul).

## Tidak Dipakai (dan alasannya)

| Library | Alasan |
|---|---|
| `github.com/google/generative-ai-go` | SDK lama, digantikan `google.golang.org/genai` |
| chi / Echo / Fiber | Sudah memakai Gin; satu framework saja |
| GORM | Overkill untuk 3 tabel; `database/sql` lebih transparan |
| `mattn/go-sqlite3` | Butuh CGO, menyulitkan cross-compile |
| `go-git` | Tidak memakai credential helper user untuk push/pull |
| zap / zerolog | `slog` sudah cukup |
| google/wire | DI manual masih sederhana; pertimbangkan nanti |

## Aturan Menambah Dependency

1. Cek dulu apakah stdlib cukup.
2. Library harus aktif dirawat (rilis dalam 12 bulan terakhir) dan berlisensi permisif (MIT, BSD, Apache-2.0).
3. Library eksternal hanya diimpor di `pkg/` atau satu file adapter, jangan menyebar ke service.
4. Tambahkan ke tabel di dokumen ini beserta alasannya dalam PR yang sama.
5. Jalankan `go mod tidy` dan `govulncheck ./...` sebelum merge.
