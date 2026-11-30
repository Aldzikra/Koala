# API

HTTP API untuk core service Koala. Dipakai oleh CLI dan klien lain di masa depan.

- Base URL (default): `http://localhost:8080`
- Prefix versi: `/v1`
- Format: JSON (`Content-Type: application/json`)
- Streaming: Server-Sent Events (`text/event-stream`)
- Auth (MVP): tidak ada, server hanya listen di `127.0.0.1`. Opsional header `Authorization: Bearer <token>` bila `KOALA_API_TOKEN` diset.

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
| 401 | `UNAUTHORIZED` | Token salah/tidak ada |
| 404 | `NOT_FOUND` | Session/resource tidak ditemukan |
| 409 | `CONFIRMATION_REQUIRED` | Tool butuh persetujuan user |
| 429 | `RATE_LIMITED` | Rate limit Gemini |
| 502 | `PROVIDER_ERROR` | Error dari Gemini |
| 504 | `TIMEOUT` | Request melebihi batas waktu |
| 500 | `INTERNAL_ERROR` | Error internal |

## Health

### `GET /health`

```json
{ "data": { "status": "ok", "version": "0.1.0" } }
```

## Session

Satu sesi aktif per repository (seperti Claude Code). Tidak ada session ID di API publik; sesi ditentukan oleh `repo_root`.

### `GET /v1/session?repo_root=/path`
Sesi aktif beserta riwayat pesan. Dibuat otomatis jika belum ada.

```json
{
  "data": {
    "repo_root": "/home/user/project",
    "started_at": "2026-11-30T04:16:00Z",
    "messages": [ { "role": "user", "content": "..." } ]
  }
}
```

### `POST /v1/session/clear`
Mengarsipkan sesi aktif dan memulai sesi baru (`/clear` di CLI).

Request: `{ "repo_root": "/home/user/project" }` · Response `204`.

## Messages (Chat)

### `POST /v1/session/messages`
Mengirim pesan ke sesi aktif.

Request:
```json
{
  "repo_root": "/home/user/project",
  "message": "Jelaskan bagaimana auth bekerja",
  "stream": true,
  "context": {
    "files": ["internal/auth/service.go"],
    "include_git_diff": false
  },
  "tools_enabled": true
}
```

#### Non-streaming (`stream: false`) — Response `200`
```json
{
  "data": {
    "message_id": "msg_01H...",
    "role": "assistant",
    "content": "Auth di project ini ...",
    "tool_calls": [
      { "id": "tc_1", "name": "grep", "args": { "pattern": "auth" }, "status": "success" }
    ],
    "usage": { "input_tokens": 1200, "output_tokens": 340 }
  }
}
```

#### Streaming (`stream: true`) — SSE events

```
event: token
data: {"text": "Auth di "}

event: tool_call
data: {"id": "tc_1", "name": "grep", "args": {"pattern": "auth"}}

event: tool_result
data: {"id": "tc_1", "status": "success", "truncated": false}

event: confirmation_required
data: {"id": "tc_2", "name": "git_push", "args": {"remote": "origin", "branch": "feat/refresh"}, "preview": "3 commit → origin/feat/refresh"}

event: done
data: {"message_id": "msg_01H...", "usage": {"input_tokens": 1200, "output_tokens": 340}}

event: error
data: {"code": "PROVIDER_ERROR", "message": "..."}
```

## Tool Confirmation

### `POST /v1/session/tool-calls/{tool_call_id}/confirm`

Request:
```json
{ "approved": true }
```

Response `200`: melanjutkan tool loop; bila request awal streaming, event berikutnya dikirim pada stream yang sama.

## Tools

### `GET /v1/tools`
List tools yang tersedia.

```json
{
  "data": [
    { "name": "read_file", "description": "Read file content", "requires_confirmation": false },
    { "name": "write_file", "description": "Write file content", "requires_confirmation": true },
    { "name": "list_dir", "description": "List directory", "requires_confirmation": false },
    { "name": "grep", "description": "Search text in files", "requires_confirmation": false },
    { "name": "git_status", "description": "Working tree status", "requires_confirmation": false },
    { "name": "git_commit", "description": "Commit staged changes", "requires_confirmation": true },
    { "name": "git_push", "description": "Push branch to remote", "requires_confirmation": true },
    { "name": "git_pull", "description": "Pull from remote", "requires_confirmation": true }
  ]
}
```

## Repository Context

### `GET /v1/repository/tree?root=/path&depth=3`
### `GET /v1/repository/git/status?root=/path`
### `GET /v1/repository/git/diff?root=/path&staged=true`

## Git

Semua endpoint menerima `repo_root`. Operasi tulis yang dipanggil langsung lewat endpoint dianggap sudah dikonfirmasi oleh klien (CLI menampilkan konfirmasi sebelum memanggil).

| Method | Endpoint | Body / Query | Keterangan |
|---|---|---|---|
| GET | `/v1/git/status` | `repo_root` | Status working tree |
| GET | `/v1/git/diff` | `repo_root`, `staged` | Diff |
| GET | `/v1/git/log` | `repo_root`, `limit` | Riwayat commit |
| GET | `/v1/git/branches` | `repo_root` | Daftar branch + upstream |
| POST | `/v1/git/add` | `{ "paths": ["."] }` | Stage file |
| POST | `/v1/git/commit-message` | `{ "style": "conventional" }` | Usulan commit message |
| POST | `/v1/git/commit` | `{ "message": "..." }` | Commit staged changes |
| POST | `/v1/git/branches` | `{ "name": "feat/x", "switch": true }` | Buat branch |
| POST | `/v1/git/switch` | `{ "branch": "main" }` | Pindah branch |
| POST | `/v1/git/stash` | `{ "action": "push" \| "pop" }` | Stash |
| POST | `/v1/git/fetch` | `{ "remote": "origin" }` | Fetch |
| POST | `/v1/git/pull` | `{ "remote": "origin", "branch": "main" }` | Pull (fast-forward atau merge) |
| POST | `/v1/git/push` | `{ "remote": "origin", "branch": "feat/x", "set_upstream": true }` | Push; `force` ditolak |

Contoh respons push:
```json
{ "data": { "remote": "origin", "branch": "feat/x", "pushed_commits": 3, "upstream_set": true } }
```

Error khusus Git:

| HTTP | Code | Keterangan |
|---|---|---|
| 409 | `GIT_CONFLICT` | Pull menghasilkan konflik; `details.files` berisi daftar file |
| 409 | `GIT_NON_FAST_FORWARD` | Push ditolak, perlu pull dulu |
| 401 | `GIT_AUTH_FAILED` | Kredensial remote gagal (SSH/credential helper) |
| 400 | `GIT_NOTHING_TO_COMMIT` | Tidak ada perubahan staged |
| 403 | `GIT_FORBIDDEN_OP` | Operasi tidak diizinkan (force push, rebase) |

## Versioning

- Breaking change → `/v2`.
- Field baru yang opsional boleh ditambahkan di `/v1` tanpa versi baru.
