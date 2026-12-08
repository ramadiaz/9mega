# 9mega API

Backend Laravel Go untuk 9mega: router multi akun MEGA.nz. Sesi MEGA hanya hidup di server, terenkripsi AES-256-GCM dengan `MEGA_VAULT_KEY`. Password MEGA tidak pernah disimpan.

## Menjalankan

1. Salin `.env.example` ke `.env`, isi `DATABASE_URL`, jalankan `go run . key:generate`.
2. Buat kunci vault: `openssl rand -base64 32`, isi `MEGA_VAULT_KEY`.
3. `go run . migrate`
4. `go run . serve`

Frontend (`../app`) memanggil `/api/*` lewat rewrite Next ke `http://127.0.0.1:8787`.

## Paket

- `mega`: klien protokol MEGA (login, tree, stream download/upload, event)
- `pool`: klien per akun, restore sesi lazy, kuota, penanda ESID
- `routing`: pemilihan akun untuk unggah otomatis
- `transfer`: job salin/pindah lintas akun, riwayat, siaran SSE
- `security`, `vault`: TOTP, guard same-origin, enkripsi
- `handlers/*`: auth, settings, accounts, files, uploads (unduh, zip, unggah), jobs, events, transfers

## Tes

`go test -race ./...` (butuh Postgres dengan database `mega_router_test`).

## Jalur byte langsung

Byte berkas tidak lewat VPS (bandwidth terbatas). Server hanya mengurus JSON:

- Unggah: `POST /api/upload/direct/init`, browser mengirim chunk terenkripsi ke storage MEGA, lalu `PATCH` progres dan `POST .../complete`.
- Unduh: `GET /api/files/{account}/{node}/direct` mengembalikan URL dan kunci berkas; browser mendekripsi sendiri (Service Worker `/__dl/...`).
- ZIP: `POST /api/files/zip/plan`, ZIP disusun di browser.
- Salin/pindah lintas akun: export link di sumber, import di target, lalu link dicabut. Tanpa byte lewat server mana pun.

Endpoint proxy lama (`POST /api/upload`, `GET .../download`, `POST /api/files/zip`) tetap ada sebagai fallback.

## Production

`deploy/Caddyfile` memisahkan `/api/*` ke Go (tanpa buffering untuk SSE) dan sisanya ke Next. Set `APP_ENV=production` agar cookie sesi `Secure`.
