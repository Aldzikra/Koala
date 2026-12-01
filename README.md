# Koala

Koala adalah AI coding assistant di terminal, ditenagai Google Gemini. Koala membaca repo, menulis file, dan menjalankan workflow Git (stage, commit, branch, stash, pull, push), dengan izin kamu untuk setiap perubahan.

## Quickstart

Butuh `git` dan [API key Google AI Studio](https://aistudio.google.com/apikey).

1. Build (butuh Go sesuai `go.mod`):

   ```bash
   make build
   ```

2. Simpan API key sebagai environment variable:

   ```bash
   export GEMINI_API_KEY=...
   ```

3. Jalankan di dalam repo:

   ```bash
   ./bin/koala
   ```

## Pemakaian

| Perintah | Fungsi |
|---|---|
| `koala` | Sesi interaktif |
| `koala "pesan"` | Satu pertanyaan lalu selesai |
| `koala commit [-a] [-m pesan] [-y]` | Commit, pesan dibuat dari diff |
| `koala push [-y]` / `koala pull [-y]` | Sinkron dengan remote |
| `koala config [show\|get\|set]` | Lihat atau ubah konfigurasi |
| `koala --file path` | Sertakan file sebagai konteks |

Di dalam sesi: `/help`, `/commit [pesan]`, `/push`, `/pull`, `/permissions`, `/clear`, `/exit`. Ketik `@` untuk menyertakan file.

## Izin

Tool baca berjalan langsung. Tool yang mengubah file atau Git menampilkan pratinjau lalu bertanya:

1. **Yes**: sekali ini saja
2. **Yes, and don't ask again for …**: tool ini saja
3. **Yes, allow all and don't ask again**: semua tool, termasuk push
4. **No**: tolak dan hentikan

Pilihan 2 dan 3 berlaku sampai Koala ditutup. `shift+tab` mengganti mode: tanya → accept edits → plan (read-only). `/permissions reset` mengembalikan ke mode tanya. Force push, rebase, dan shell bebas tidak tersedia.

## Keyboard

| Tombol | Fungsi |
|---|---|
| `↑` `↓` | Pindah baris, lalu riwayat |
| `ctrl+r` | Cari riwayat |
| `alt+enter`, `ctrl+j`, `\`+`enter` | Baris baru |
| `ctrl+a` `ctrl+e`, `home` `end` | Awal / akhir baris |
| `alt+←` `alt+→`, `ctrl+←` `ctrl+→` | Pindah per kata |
| `ctrl+u` `ctrl+k` `ctrl+w`, `ctrl+y` | Hapus, tempel kembali |
| `ctrl+_` | Undo |
| `tab` | Lengkapi perintah atau file |
| `esc` | Hentikan jawaban; dua kali untuk mengosongkan input |
| `ctrl+o` | Output tool lengkap |
| `ctrl+l` / `ctrl+z` | Gambar ulang / suspend |
| `ctrl+c` / `ctrl+d` dua kali | Keluar |

Pesan yang dikirim saat Koala bekerja akan masuk antrean.

## Konfigurasi

Prioritas: flag, environment, `~/.koala/config.yaml`, default. Lihat [config.example.yaml](config.example.yaml) dan [.env.example](.env.example).

Pesan, konteks file, dan hasil tool dikirim ke Google Gemini. File rahasia (`.env`, `*.pem`, `*.key`, dan sejenisnya) ditolak oleh tool file, tetapi isi file rahasia yang sudah dilacak Git bisa muncul di diff. Riwayat disimpan lokal di `~/.koala/koala.db`.

## Pengembangan

```bash
make test
```

```bash
make lint
```

```bash
make coverage-check
```

Dokumentasi: [arsitektur](docs/ARCHITECTURE.md), [HTTP API](docs/API.md), [scope](docs/MVP_SCOPE.md). Rilis dibuat GoReleaser saat tag `v*` di-push.
