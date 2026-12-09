# Clean Architecture

## Why Feature Based

Project ini memakai **feature-based (package by feature)**, bukan **layer-based (package by layer)**.

Layer-based:

```
internal/
  handlers/   assistant.go, session.go, tool.go
  services/   assistant.go, session.go, tool.go
  repositories/ ...
```

Feature-based:

```
internal/
  assistant/  handler.go, service.go, repository.go
  session/    handler.go, service.go, repository.go
  tool/       handler.go, service.go, repository.go
```

Alasan memilih feature-based:

1. **Kohesi tinggi** — semua kode satu fitur ada di satu folder. Mengubah fitur session cukup membuka `internal/session/`.
2. **Coupling rendah** — antar fitur hanya berkomunikasi lewat interface publik, bukan saling mengakses internal.
3. **Cocok dengan Go** — nama package jadi bermakna (`session.Service`, bukan `services.SessionService`).
4. **Skala lebih baik** — project ini akan bertambah fitur (review, refactor, agent). Menambah fitur = menambah folder, tidak menyentuh folder lain.
5. **Mudah dihapus/diekstrak** — fitur bisa dipindah ke service terpisah di masa depan.
6. **Menghindari import cycle** — di layer-based, package `services` cenderung saling bergantung secara melingkar.

Trade-off: ada sedikit pengulangan pola (setiap fitur punya file `dto.go`, `handler.go`, dll). Ini diterima demi konsistensi.

## Folder Structure

```
koala/
├── cmd/
│   └── api/
│       └── main.go          # composition root: wiring dependency
│
├── internal/                # kode privat aplikasi
│   ├── assistant/           # orkestrasi chat & tool loop
│   ├── repository/          # konteks repository (tree, file, git)
│   ├── tool/                # registry & executor tools
│   ├── prompt/              # template system prompt
│   ├── session/             # session & riwayat pesan
│   └── config/              # loading konfigurasi
│
├── pkg/                     # library reusable, tanpa logika bisnis
│   ├── llm/                 # kontrak LLM netral (stdlib-only)
│   ├── gemini/              # adapter Google Gen AI SDK
│   ├── openai/              # adapter API kompatibel OpenAI
│   ├── anthropic/           # adapter Anthropic SDK
│   ├── git/                 # wrapper git
│   ├── logger/
│   ├── middleware/          # request ID, logging, recovery
│   ├── response/            # format respons HTTP standar
│   ├── validator/
│   └── utils/
│
├── migrations/              # SQL migration
├── prompts/                 # file template prompt (.md / .tmpl)
└── docs/
```

> Catatan penamaan: `internal/repository` adalah **fitur** konteks repository Git. File `repository.go` di setiap fitur adalah **layer data access**. Keduanya berbeda; jika membingungkan, fitur ini bisa diganti nama menjadi `internal/workspace`.

### Isi file per fitur

| File | Isi |
|---|---|
| `routes.go` | Registrasi route HTTP fitur |
| `handler.go` | Parsing request, validasi DTO, memanggil service, menulis response |
| `dto.go` | Struct request/response (kontrak API) |
| `service.go` | Logika bisnis; mendefinisikan interface yang dibutuhkan |
| `repository.go` | Akses data (DB, file system) |
| `model.go` | Entity domain |
| `test/` | Unit & integration test fitur |

> Go idiom umumnya menaruh test di samping file (`service_test.go`). Folder `test/` dipakai untuk konsistensi tim; test di sana memakai package `assistant_test` (black-box). Satu pengecualian yang disengaja: test TUI bersifat white-box dan tinggal di `internal/cli/tui/*_test.go` (lihat bagian CLI Packages).

## Layers

```
Handler        (HTTP, DTO, validasi input)
   ↓
Service        (logika bisnis, orkestrasi)
   ↓
Repository     (penyimpanan & akses data)
   ↓
External       (SQLite, file system, provider LLM, git)
```

| Layer | Boleh | Tidak boleh |
|---|---|---|
| Handler | Memanggil service, mapping DTO ↔ model, memakai `*gin.Context` | Query DB, memanggil provider LLM langsung |
| Service | Memanggil repository & provider via interface | Mengetahui HTTP (`*gin.Context`, status code) |
| Repository | Query DB / baca file | Logika bisnis |
| External (`pkg/`) | Bicara dengan sistem luar | Import `internal/` |

## Dependency Rules

1. Dependency selalu mengarah ke dalam: `handler → service → repository`.
2. `pkg/` **tidak boleh** import `internal/`.
3. Fitur tidak boleh import struct konkret fitur lain; gunakan interface yang didefinisikan oleh **konsumen**.
4. `model.go` tidak bergantung pada apa pun selain standard library.
5. Hanya `cmd/api/main.go` yang mengenal semua implementasi konkret.
6. `context.Context` selalu menjadi parameter pertama di service dan repository.
7. `pkg/llm` hanya boleh import standard library. Provider (`pkg/gemini`,
   `pkg/openai`, `pkg/anthropic`) tidak boleh saling import; masing-masing
   adalah adapter di atas `pkg/llm`. Pemilihan adapter hanya di
   `internal/provider`.

Contoh: `assistant` butuh session, tapi tidak import `session.Service` secara langsung:

```go
// internal/assistant/service.go
type SessionStore interface {
    AppendMessage(ctx context.Context, sessionID string, msg Message) error
    History(ctx context.Context, sessionID string) ([]Message, error)
}
```

Contoh handler & routes dengan Gin:

```go
// internal/assistant/routes.go
func RegisterRoutes(rg *gin.RouterGroup, h *Handler) {
    s := rg.Group("/session")
    s.POST("/messages", h.SendMessage)
}

// internal/assistant/handler.go
func (h *Handler) SendMessage(c *gin.Context) {
    var req SendMessageRequest
    if err := c.ShouldBindJSON(&req); err != nil {
        response.ValidationError(c, err)
        return
    }
    // service hanya menerima context.Context, bukan *gin.Context
    res, err := h.svc.Send(c.Request.Context(), req.ToInput())
    if err != nil {
        response.Error(c, err)
        return
    }
    response.OK(c, ToResponse(res))
}
```

## CLI Packages

Fase 4a memisahkan `theme` dan `render`. Fase 4b memecah sisa `internal/cli`
menjadi paket `app` dan `tui`, sehingga `internal/cli` hanya berisi perintah
Cobra. Arah dependensinya satu arah: `cli` → `tui` → `app` → `render` → `theme`.

```
internal/cli/
  *.go            # perintah Cobra + alur CLI (root, auth, connect, picker,
                  # git, chat, settings, prompt)
  app/            # wiring aplikasi, turn git, commit message, welcome,
                  # preview, dan helper terminal
  tui/            # Bubble Tea: model, update, view, transcript, sidebar,
                  # dialog izin, status bar
  render/         # rendering murni (markdown, tool output, diff, mascot, teks)
  theme/          # palet Night Fur + lipgloss styles
  test/           # integration/e2e black-box (auth, import boundary)
```

Aturan dependensi:

1. `theme` hanya boleh import `github.com/charmbracelet/lipgloss`. Tidak ada
   `os`, `exec`, filesystem, atau package `internal/` lain.
2. `render` hanya boleh bergantung pada `theme` dan (opsional) `pkg/llm`.
   Tidak ada I/O, `internal/cli`, `internal/assistant`, `internal/session`,
   atau `internal/config`.
3. `app` adalah wiring aplikasi. Ia boleh import domain (`assistant`,
   `session`, `config`, `tool`, `git`, dan sejenisnya) serta `render`/`theme`,
   tetapi tidak boleh import `internal/cli`, `internal/cli/tui`, `cobra`, atau
   `bubbletea`.
4. `tui` boleh import `app`, `render`, `theme`, dan tipe domain yang
   ditampilkannya, tetapi tidak boleh import `internal/cli` (paket perintah)
   atau `cobra`. Terminal diserahkan kembali ke subcommand lewat
   `Options.Settings`, yang membangun `*exec.Cmd` dan dijalankan dengan
   `tea.ExecProcess`, sehingga handoff terminal tetap sama seperti sebelumnya.
5. `internal/cli` adalah lapisan perintah: boleh import semua paket di atas.
   Karena itu hanya `cli` yang tahu Cobra dan hanya `cli` yang melakukan
   wiring akhir.
6. Import-boundary dijaga test `go list` di `internal/cli/test/imports_test.go`,
   `internal/cli/render/test`, dan `internal/cli/theme/test`, mengikuti pola
   `pkg/llm/test/imports_test.go`.

Pembacaan file dan git tetap di `app`: `render.Preview` menerima isi lama
(`oldContent`, `oldOK`) dan patch staging sebagai parameter, bukan pointer
`*app`. Data app untuk renderer dikirim lewat struct kecil, misalnya
`render.WelcomeInfo`, bukan `*app`.

Konsekuensinya, perubahan warna atau style hanya menyentuh `theme`, perubahan
format output hanya menyentuh `render`, perubahan interaksi hanya menyentuh
`tui`, dan perubahan wiring hanya menyentuh `app`. Golden TUI byte-identik
menjadi jaring pengaman bahwa pemecahan ini tidak mengubah tampilan.

## Full Dependency Map

Setelah fase 5, arah dependensi production code adalah:

```
cmd/koala ─┐
cmd/api  ──┴─→ internal/cli ─→ internal/cli/tui ─→ internal/cli/app ─┐
                    │                  │                  │          │
                    │                  └─→ internal/tool ─┼─→ pkg/git
                    │                                     ├─→ pkg/llm
                    ├─→ internal/cli/render ─→ theme      │
                    ├─→ internal/provider ─→ pkg/{gemini,openai,anthropic}
                    │                              └─→ pkg/llm (stdlib only)
                    ├─→ internal/assistant ─→ internal/{prompt,repository,session,tool}
                    ├─→ internal/config
                    ├─→ internal/session ─→ migrations
                    └─→ pkg/{git,llm,logger}
```

Aturan yang dijaga `depguard`:

- `pkg/*` tidak pernah import `internal/*`.
- `pkg/llm` hanya standard library; provider adalah adapter tipis di atasnya.
- `pkg/openai` dan `pkg/anthropic` tidak saling import, dan tidak boleh import
  `pkg/gemini`; pemilihan adapter hanya di `internal/provider`.
- `internal/cli/render` hanya boleh import `theme` (dan `pkg/llm` bila perlu);
  tidak ada I/O atau package aplikasi.
- `internal/cli/app` tidak boleh import `cobra`, `bubbletea`, atau `tui`.
- `internal/cli/tui` tidak boleh import `cobra` atau package perintah
  `internal/cli`.
- `cmd/*` adalah satu-satunya composition root yang mengenal semua
  implementasi konkret.

### White-box TUI tests

Test integrasi repo ini tinggal di folder `test/` dan memakai package
black-box. Test TUI adalah **pengecualian yang disengaja**: model Bubble Tea
punya banyak state internal (dialog, undo, viewport, sidebar) yang tidak masuk
akal diekspos hanya untuk test. Karena itu test TUI berada di
`internal/cli/tui/*_test.go` dengan `package tui` (white-box), dan `testdata`
golden ikut pindah ke `internal/cli/tui/testdata`. `auth_test.go` dan
`e2e_test.go` tetap black-box di `internal/cli/test`.

## Interface Design

Prinsip:

- **Interface kecil** (1–3 method).
- **Didefinisikan di sisi pemakai**, bukan di sisi implementasi.
- **Return struct, accept interface.**

Contoh provider LLM (kontrak ada di `pkg/llm`, dipakai lintas fitur):

```go
// pkg/llm/client.go
type Client interface {
    Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
    Stream(ctx context.Context, req ChatRequest) (<-chan StreamChunk, error)
    Models(ctx context.Context) ([]string, error)
}

// internal/assistant/service.go
type ToolExecutor interface {
    Declarations() []llm.ToolDeclaration
    Execute(ctx context.Context, name string, args json.RawMessage) (tool.Result, error)
}
```

Contoh tool:

```go
// internal/tool/model.go
type Tool interface {
    Name() string
    Description() string
    Schema() JSONSchema
    RequiresConfirmation() bool
    Run(ctx context.Context, args json.RawMessage) (Result, error)
}
```

## Dependency Injection

Memakai **constructor injection manual** (tanpa framework DI). Wiring dilakukan di `cmd/api/main.go`.

```go
func main() {
    cfg := config.MustLoad()
    log := logger.New(cfg.LogLevel)

    db := mustOpenSQLite(cfg.DBPath)

    llmClient := provider.New(ctx, cfg)
    gitClient := git.New(cfg.RepoRoot)

    sessionRepo := session.NewRepository(db)
    sessionSvc := session.NewService(sessionRepo)

    promptSvc := prompt.NewService(cfg.PromptsDir)

    toolSvc := tool.NewService(cfg.RepoRoot,
        tool.NewReadFile(), tool.NewWriteFile(),
        tool.NewListDir(), tool.NewGrep(),
    )

    assistantSvc := assistant.NewService(llmClient, sessionSvc, promptSvc, toolSvc, log)

    gin.SetMode(cfg.GinMode)
    r := gin.New()
    r.Use(middleware.RequestID(), middleware.Logger(log), gin.Recovery())

    v1 := r.Group("/v1")
    assistant.RegisterRoutes(v1, assistant.NewHandler(assistantSvc))
    session.RegisterRoutes(v1, session.NewHandler(sessionSvc))

    serve(r, cfg.HTTPAddr)
}
```

Keuntungan:

- Dependency eksplisit dan mudah dibaca.
- Mudah di-mock untuk test (cukup implementasi interface palsu).
- Tidak ada magic/reflection.

Jika wiring makin besar, pertimbangkan `google/wire` (compile-time DI).

## Adding Things

Every extension follows the same rule: put behaviour in the owning feature,
keep `render` pure, and register the new piece in exactly one place.

### Menambah tool baru

1. Buat file baru di `internal/tool/<nama>.go` dengan `package tool`.
2. Embed `spec` dan isi `name`, `description`, `schema` (pakai `llm.Schema`),
   dan `confirm` di constructor. Contoh paling kecil: `ReadFileTool`.
3. Implementasikan `Run(ctx, args)`:
   - gunakan `decodeArgs[T]` untuk argumen ketat, atau `decodeArgsLenient[T]`
     bila input rusak boleh diperlakukan sebagai nol;
   - kembalikan `Result{Error: ...}` untuk kegagalan yang harus dibaca model,
     dan `error` hanya untuk kegagalan protokol.
4. Daftarkan constructor di `tool.NewDefaultService` (`internal/tool/service.go`).
5. Bila tool butuh konfirmasi yang bergantung argumen, implementasikan
   `ArgsConfirmer` (`NeedsConfirmation`), jangan hanya `RequiresConfirmation`.
6. Perbarui `internal/tool/test/testdata/declarations.golden` dengan sengaja
   (test ini menjaga nama, deskripsi, dan schema tetap byte-identik).
7. Tambahkan formatter output bila tool menghasilkan teks baru (lihat bawah).

### Menambah provider LLM

1. Buat `pkg/<provider>/client.go` dan `convert.go` yang mengimplementasikan
   `llm.Client` (`Chat`, `Stream`, `Models`). Hanya import standard library dan
   `pkg/llm`; jangan import provider lain.
2. Tambahkan entri ke `config.Providers` (`internal/config/provider.go`) dengan
   `ID`, `Name`, `BaseURL`, `KeyURL`, dan flag `StreamUsage`/`KeyOptional` bila
   perlu. ID ini yang dipakai `config.Active()` dan `koala provider`.
3. Tambahkan cabang di `provider.New` (`internal/provider/provider.go`) yang
   membangun client dari `cfg.Active()` dan `cfg.LLM.*`.
4. Tambahkan request golden test di `pkg/<provider>/test` beserta
   `testdata/chat_request.golden`, mengikuti provider yang sudah ada.
5. Pastikan `pkg/llm/test/imports_test.go` dan aturan `depguard`
   `providers-independent` tetap lolos: `go list -deps` tidak boleh menemukan
   import antar-provider.

### Menambah formatter output tool

1. Tulis `formatXLine(line string) string` di `internal/cli/render`, idealnya di
   file `toolfmt_<grup>.go`. Formatter hanya memakai `theme.Styles`; tidak boleh
   membaca file, menjalankan proses, atau menyentuh `app`/`tui`.
2. Daftarkan di `toolFormatter` (`internal/cli/render/toolfmt.go`):
   `gitToolFormatter` untuk tool git, `fileToolFormatter` untuk file/readme,
   atau tambahkan grup baru bila perlu.
3. Tambahkan test di `internal/cli/render/test` dan, bila tampilan TUI berubah,
   perbarui golden transcript dengan `make golden-update` serta alasan di pesan
   commit.
4. Jalankan `make golden` tanpa `-update` untuk memastikan snapshot lain tidak
   ikut berubah.
