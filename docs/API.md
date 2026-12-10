# API

HTTP API untuk core service Koala. Dipakai oleh CLI dan klien lain di masa depan.

- Base URL (default): `http://localhost:8080`
- Prefix versi: `/v1`
- Format: JSON (`Content-Type: application/json`)
- Streaming: Server-Sent Events (`text/event-stream`)
- Auth: tidak ada. Server default hanya listen di `127.0.0.1`; jangan diekspos ke jaringan.

Dokumen ini hanya memuat endpoint yang benar-benar ada di v1. Operasi Git dan tool tidak punya endpoint sendiri: pakai CLI (`koala commit`, `koala push`, `koala pull`) atau chat.

## Format Respons Standar

Sukses:

```json
{
  "data": { },
  "meta": { "request_id": "req_01H..." }
}
```

Error:

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "message is required",
    "details": { "field": "message" }
  },
  "meta": { "request_id": "req_01H..." }
}
```

### Kode Error

| HTTP | Code | Keterangan |
|---|---|---|
| 400 | `VALIDATION_ERROR` | Input tidak valid |
| 404 | `NOT_FOUND` | Session tidak ditemukan |
| 429 | `RATE_LIMITED` | Rate limit Gemini |
| 502 | `PROVIDER_ERROR` | Error dari Gemini |
| 504 | `TIMEOUT` | Request melebihi batas waktu |
| 500 | `INTERNAL_ERROR` | Error internal (detail tidak dibocorkan) |

Header `X-Request-ID` ada di setiap respons dan sama dengan `meta.request_id`.

## Health

### `GET /health`

```json
{ "data": { "status": "ok", "version": "1.3.0" }, "meta": { "request_id": "req_01H..." } }
```

## Session

Satu sesi aktif per repository. Tidak ada session ID di API publik; sesi ditentukan oleh `repo_root`.

### `GET /v1/session?repo_root=/path`
Sesi aktif beserta riwayat pesan. Dibuat otomatis jika belum ada.

```json
{
  "data": {
    "repo_root": "/home/user/project",
    "started_at": "2026-11-30T04:16:00Z",
    "messages": [
      { "id": "msg_01H...", "role": "user", "content": "...", "created_at": "2026-11-30T04:16:05Z" }
    ]
  }
}
```

### `POST /v1/session/clear`
Mengarsipkan sesi aktif dan memulai sesi baru (`/clear` di CLI).

Request: `{ "repo_root": "/home/user/project" }` · Response `204`.

## Messages (Chat)

### `POST /v1/session/messages`

| Field | Wajib | Keterangan |
|---|---|---|
| `message` | ya | Pesan user |
| `repo_root` | tidak | Default: working directory server |
| `stream` | tidak | `true` = SSE |
| `context.files` | tidak | Path relatif repo, maks. 20 file / 256 KB |
| `context.include_git_diff` | tidak | Diterima, belum dipakai |
| `tools_enabled` | tidak | Default `false` |

```json
{
  "repo_root": "/home/user/project",
  "message": "Jelaskan bagaimana auth bekerja",
  "stream": true,
  "context": { "files": ["internal/auth/service.go"] },
  "tools_enabled": true
}
```

#### Aturan tool lewat API
- Hanya tool baca yang berjalan: `read_file`, `list_dir`, `grep`, `git_status`, `git_diff`, `git_log`, `git_branches`.
- Tool yang mengubah sesuatu selalu ditolak, karena API tidak punya jalur konfirmasi.
- Tool hanya aktif bila `repo_root` sama dengan repo root server; selain itu request berjalan tanpa tool.

#### Non-streaming (`stream: false`) — Response `200`
```json
{
  "data": {
    "message_id": "msg_01H...",
    "role": "assistant",
    "content": "Auth di project ini ...",
    "tool_calls": [],
    "usage": { "input_tokens": 1200, "output_tokens": 340 }
  },
  "meta": { "request_id": "req_01H..." }
}
```

`tool_calls` selalu kosong di v1; pakai streaming untuk melihat tool yang dijalankan.

#### Streaming (`stream: true`) — SSE events

```
event: token
data: {"text": "Auth di "}

event: tool_call
data: {"id": "tc_1", "name": "grep", "args": {"pattern": "auth"}}

event: tool_result
data: {"id": "tc_1", "name": "grep", "status": "success", "truncated": false}

event: done
data: {"message_id": "msg_01H...", "usage": {"input_tokens": 1200, "output_tokens": 340}}

event: error
data: {"code": "PROVIDER_ERROR", "message": "..."}
```

`status` bernilai `success` atau `error`. Stream berakhir dengan tepat satu `done` atau `error`, kecuali klien memutus koneksi. Jika turn gagal setelah ada tool yang berjalan, progresnya tetap tersimpan di riwayat.

## Contoh

```bash
curl -N http://127.0.0.1:8080/v1/session/messages \
  -H 'Content-Type: application/json' \
  -d '{"message":"jelaskan repo ini","stream":true}'
```

## Versioning

- Breaking change → `/v2`.
- Field baru yang opsional boleh ditambahkan di `/v1` tanpa versi baru.
