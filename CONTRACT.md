# Kontrak 9mega (Artemis)

Arsitektur: **Next.js 16 (UI murni, `app/`, port 3000) -> rewrite `/api/*` -> Laravel Go (`api/`, port 8787) -> MEGA**.
Sumber kebenaran tipe TS: `app/lib/types.ts` (boleh MENAMBAH field opsional). Bentuk JSON Go wajib identik dengan tipe itu (tag json camelCase).

## Aturan wajib semua agent
- Dilarang menulis komentar apa pun di kode (Go, TS, CSS, config). Tidak ada `//`, `/* */`, JSDoc, eslint-disable, ts-ignore, nolint.
- Nama variabel, fungsi, tipe, file, route, tabel, kolom: bahasa Inggris. Teks UI dan pesan error ke user: bahasa Inggris.
- Dilarang git commit/push. Dilarang `npm run build`. Dilarang menjalankan `next dev` dan server permanen apa pun; port 3000-3002, 3111, 5432, 7777 dipakai. Untuk tes HTTP Go boleh menjalankan binary sementara di port 18787 lalu matikan dengan pasti, atau pakai test harness framework.
- Dilarang menyentuh `app/.data/`, `app/.env.local`, `api/.env`, `api/.env.test` (jangan cetak isinya). Dilarang login ke akun MEGA asli di tes mana pun (risiko ETOOMANY); tes memakai fake.
- Next.js 16.5.0, bukan versi lama: baca `app/node_modules/next/dist/docs/` sebelum memakai API yang tidak yakin. Tailwind v4: pakai skala bawaan sebelum arbitrary value, warna lewat token tema.
- Laravel Go v0.2.0 (beta, Go 1.27, toolchain otomatis): JANGAN menebak API dari Laravel PHP. Baca docs terpasang di `/Users/xanny/go/pkg/mod/go.laravel.com@v0.2.0/docs/` dan skill di `api/.agents/skills/`. Verifikasi dengan `go build ./...`, `go vet ./...`, `gofmt -l .`, `go test ./...`.
- Pola error: Go selalu membalas `{"message":"<English>"}` dengan status tepat. TS memakai `requestJson<T>(url, init, fallbackMessage)` dari `lib/api-client.ts`.
- Jangan menulis ulang file milik agent lain; laporkan kebutuhan di ringkasan akhir.
- Database: Postgres lokal `postgres-local`, DB `mega_router` (dev, sudah termigrasi 3 tabel bawaan) dan `mega_router_test` (tes). Kredensial sudah ada di `api/.env` dan `api/.env.test`. Port server dev Go: 8787 (`SERVER_PORT`).
- Referensi gaya UI: `~/development/cloudflared-gui/src/renderer/src/components/ui.tsx`, `App.tsx`, `styles.css` (dewi Selene, gelap). Port struktur dan komponennya ke tema Artemis TERANG, bukan salin warna.

## Palet Artemis (token wajib; sumber: plugin Pantheon)
background #e6ebe6, foreground #121a14, card #dae0da, muted #d0d8d1, mutedForeground #717872, popover #d5dcd5, primary #121a14, primaryForeground #e6ebe6, secondary/accent #c8d0c8, border/input #bcc6bc, ring #3f6b4c (hijau hutan), destructive #b8322f, dim #8d938e, surface #dce2dc. Warna ok hijau #3f6b4c, warn kuning-zaitun #8a6d1f. Font tampilan wordmark: `Pantheon Artemis` (`/fonts/PantheonArtemis-700.woff2`, huruf kapital, tracking 0.06em), teks UI sistem (Segoe/SF), mono `JetBrains Mono` (`/fonts/JetBrainsMono-Regular.woff2`). Aset: `/art/artemis-{statue,stag,eye,book,deer,collage,top,bottom}.png` (pixel art dua warna hijau, transparan, render `image-rendering: pixelated`, JANGAN diperbesar non-integer terlalu agresif), `/icons/*`, favicon dan ikon di `app/app/{icon.png,apple-icon.png,favicon.ico}`.

## Kepemilikan
- Agent GO: seluruh `api/` KECUALI `api/resources/js/**` (frontend Inertia bawaan skeleton boleh dihapus; backend ini API murni). Juga `api/.env.example`, `api/README.md`.
- Agent SHELL: `app/app/globals.css`, `app/app/layout.tsx`, `app/app/manifest.ts`, `app/app/login/**`, `app/app/(app)/layout.tsx`, `app/app/(app)/page.tsx` (Beranda), `app/app/(app)/accounts/**`, `app/app/(app)/settings/**`, `app/components/ui.tsx`, `app/components/shell/**`, `app/lib/api-client.ts`, `app/lib/app-context.tsx`, `app/lib/format.ts`, `app/next.config.ts`, `app/proxy.ts`. Juga MENGHAPUS peninggalan backend Next: `app/app/api/**`, `app/app/page.tsx`, `app/lib/{crypto,vault,auth,mega-pool}.ts`, dependency `megajs`, `otplib`, `qrcode`, `@types/qrcode` dari `app/package.json` (jalankan `npm rm`).
- Agent FILES: `app/app/(app)/files/**`, `app/app/(app)/transfers/**`, `app/app/(app)/trash/**`, `app/components/files/**`, `app/lib/file-kind.ts`, `app/lib/upload-client.ts`.

## Auth (Go yang memegang semuanya)
- Admin tunggal: password (hash kuat dari framework `hashing`) + TOTP RFC 6238 (SHA1, 6 digit, 30 dtk, toleransi 1 langkah, tolak langkah yang sudah dipakai), secret TOTP terenkripsi AES-256-GCM dengan `MEGA_VAULT_KEY` (base64 32 byte, sudah ada di `api/.env`). Rate limit login 5 kali / 15 menit / IP (framework `rate-limiting`).
- Sesi: cookie `mega_session`, httpOnly, SameSite=Strict, Secure di production, 12 jam, disimpan di Postgres (driver session database). Karena cookie dan SameSite=Strict, semua method selain GET/HEAD/OPTIONS wajib lolos cek header `Origin`/`Sec-Fetch-Site` same-origin (tolak 403 bila lintas origin). Semua route kecuali `/api/auth/status|setup|setup/confirm|login` wajib sesi valid (401 + message bila tidak).
- Next hanya mengarahkan halaman: tanpa cookie `mega_session` -> redirect `/login` (validitas sebenarnya dicek Go lewat 401, klien redirect saat 401).
- Endpoint:
  - `GET /api/auth/status` -> `{configured:boolean, pendingTotp:boolean, authenticated:boolean}`
  - `POST /api/auth/setup` body `{password}` (min 12 karakter) -> `{qr:string(data URL PNG), secret:string}`; ulang saat pending mengembalikan secret yang sama; 409 bila sudah aktif
  - `POST /api/auth/setup/confirm` body `{code}` -> `{ok:true}` + set cookie
  - `POST /api/auth/login` body `{password, code}` -> `{ok:true}` + set cookie
  - `POST /api/auth/logout` -> `{ok:true}`
  - `POST /api/auth/password` body `{current,next}` (next min 12) -> `{ok:true}`; sesi aktif tetap valid, sesi lain dicabut

## Vault akun MEGA
Tabel `mega_accounts` (id MEGA handle, email, label, session terenkripsi AES-256-GCM berisi `{sid, masterKey}`, created_at, updated_at, file/tree tidak disimpan). Password MEGA tidak pernah disimpan. Login baru lewat `POST /api/accounts` (sekali per akun), lalu restore sesi dengan `LoginWithKeys`. Tangani ESID (sesi kedaluwarsa): tandai akun `error` dengan message "Sesi MEGA kedaluwarsa, login ulang akun ini" dan sediakan `POST /api/accounts/[id]/relogin` body `{password, secondFactorCode?}`.

## API (semua JSON camelCase; kecuali dicatat, butuh sesi)
Tipe merujuk `app/lib/types.ts`. `accountId` = handle user MEGA. `nodeId` = handle node MEGA. Root akun: `folderId` null.

- `GET /api/accounts` -> `{accounts: AccountSummary[]}` (kuota via `uq`, di-cache 30 dtk; akun gagal = status error + message, tidak menggagalkan seluruh respons)
- `POST /api/accounts` body `{email,password,label,secondFactorCode?}` -> `{id}`
- `PATCH /api/accounts/{id}` body `{label}` -> `{ok:true}`; `DELETE /api/accounts/{id}` -> `{ok:true}`; `POST /api/accounts/{id}/relogin`
- `GET /api/overview` -> `OverviewResponse`
- `GET /api/files?view=browse|trash|favorites|recent&account=<id>&folder=<id>` -> `FileListResponse`
  - browse tanpa account: root gabungan (isi root tiap akun siap; tiap item membawa accountId/accountLabel). Dengan account(+folder): isi folder. `path` untuk breadcrumb, elemen pertama selalu `{accountId:null,folderId:null,name:"Semua akun"}`.
  - trash/favorites/recent lintas akun (atau satu akun bila `account`). recent = 50 terbaru.
  - Urut: folder dulu lalu nama natural A-Z (kecuali recent: terbaru dulu).
- `GET /api/files/search?q=` -> `{items: FileItem[]}` (maks 200, nama mengandung q, tanpa sampah)
- `POST /api/files/folder` body `{accountId,parentId,name}` -> `{item}`
- `PATCH /api/files/{accountId}/{nodeId}` body `{name?,favorite?}` -> `{item}`
- `DELETE /api/files/{accountId}/{nodeId}?permanent=1` -> `{ok:true}` (tanpa permanent: ke sampah)
- `POST /api/files/{accountId}/{nodeId}/restore` -> `{ok:true}`
- `POST /api/files/{accountId}/{nodeId}/share` -> `{url}`; `DELETE` path sama -> `{ok:true}`
- `POST /api/trash/empty` body `{accountId?}` -> `{ok:true}`
- `POST /api/files/transfer` body `{operation:"move"|"copy", items:NodeRef[], target:FolderTarget}` -> `{jobId:string|null, done:boolean}`. Satu akun: langsung (move = `m`, copy = `p` dengan key node). Lintas akun: job stream (unduh lalu unggah; move menghapus sumber setelah sukses; folder rekursif).
- `GET /api/files/{accountId}/{nodeId}/download?inline=1` stream, `Content-Length`, `Content-Disposition` (RFC 5987 untuk nama non-ASCII), `Content-Type` dari ekstensi, `Accept-Ranges: bytes`, `Range` -> 206. Folder -> 400.
- `POST /api/files/zip` body `{items:NodeRef[]}` -> stream ZIP (method store, ZIP64 bila perlu, folder rekursif, `arsip.zip`), pakai `archive/zip` stdlib, tanpa buffering penuh.
- `POST /api/upload?account=auto|<id>&folder=<id|root>&name=<nama>&size=<byte>` body = byte mentah (streaming, tanpa batas ukuran, JANGAN buffer di memori/disk). `auto` memilih akun menurut `Settings.routingStrategy` yang punya ruang >= size + reserveBytes dan tidak di `excludedAccountIds`; `auto` mengabaikan `folder` (ke root akun). 507 + message Inggris bila tidak ada yang muat. Respons `{item}`. Upload juga membuat `Job` (operation upload) supaya muncul di Transfer dan SSE.
- `GET /api/jobs` -> `{jobs: Job[]}` (terbaru dulu, maks 100); `DELETE /api/jobs/{id}` batalkan; `POST /api/jobs/clear`
- `GET /api/events` SSE (`text/event-stream`, tanpa buffering/kompresi): event `job` (Job JSON), `tree` (`{accountId}` saat tree berubah dari event `sc` MEGA atau operasi lokal), `ping` tiap 25 dtk.
- `GET /api/settings` -> `Settings`; `PUT /api/settings` body `Settings` -> `Settings`

## Perluasan go-mega (vendor ke `api/mega/`, package `mega`, lisensi MIT dipertahankan)
Sumber: `~/.hermes/cache/scratch/gomega/go-mega` (t3rm1n4l/go-mega, Go 1.24). Salin ke `api/mega/`, ganti module path, rapikan. Tambahkan di dalam package: login dengan `mfa` (sudah ada `MultiFactorLogin`), `Copy(node,target)` (command `p` dengan `sm:1`, `k` terenkripsi master key), `SetFavorite` (atribut `fav` via command `a`), `Share/Unshare` link (`l` dan hapus `l` dengan `d:1`), restore dari sampah (`m` ke parent asal; simpan parent asal dari atribut `rr` MEGA bila ada, kalau tidak ke root), mengambil node berdasarkan handle, stream download berbasis `io.Reader` dengan `Range`, stream upload dari `io.Reader` (hitung chunk sambil baca; pakai `NewUpload`/`UploadChunk` secara berurutan dengan pool worker kecil), `GetQuota` dengan bandwidth bila ada, penutupan bersih goroutine `pollEvents` per akun, dan callback event node (tambah/ubah/hapus) agar server memancarkan SSE `tree`. Perbaiki bug yang ditemukan (cek `go vet`, race, kebocoran goroutine). Tes unit murni (kripto, chunking, range math) tanpa jaringan.

## Komponen UI (`components/ui.tsx`, named export, dibuat SHELL; FILES hanya memakai)
- `Button({variant?:"default"|"primary"|"danger"|"ghost", small?, busy?, ...button props})`, `Badge({tone?:"ok"|"warn"|"error"|"neutral"|"brand", children})`
- `Banner({art:"statue"|"stag"|"eye"|"book"|"deer"|"collage", title, description, tint?})`, `PageHeader({subtitle?, actions?})`, `Card({title?, actions?, children, className?})`, `ListRow({title, description?, action?, below?, wide?})`
- `Menu({items:{label,icon?,danger?,separated?,onClick}[]})`, `Field({label, hint?, children})`, `inputClass`, `textareaClass`, `Tabs({tabs,value,onChange,className?})`, `Modal({title,onClose,children,wide?})`
- `ConfirmButton({label,title,message,confirmLabel?,onConfirm,variant?,small?,disabled?,children?})`, `Notice({tone?,children})`, `EmptyState({children})`, `Progress({value,max,tone?})`, `Spinner({size?})`
- `useApp()` dari `lib/app-context.tsx` -> `{accounts, refreshAccounts(), toast(message, kind?), jobs, openUpload(), search, setSearch(v), treeVersion:number}`; `treeVersion` bertambah tiap event SSE `tree` supaya halaman memuat ulang. Provider membuka `EventSource('/api/events')`, mereconnect otomatis, dan redirect `/login` saat 401.
- `lib/format.ts`: `formatBytes(n)`, `formatDate(unixSeconds)`, `formatPercent(used,total)`.
- Rute: `/` Beranda, `/files`, `/transfers`, `/trash`, `/accounts`, `/settings`, `/login`.
- Upload dari klien memakai `XMLHttpRequest` dengan `body = File` (browser menstream dari disk, tidak masuk memori) dan `upload.onprogress`.

## Jalur byte langsung (browser <-> MEGA), VPS hanya JSON
Alasan: VPS 20 Mbps dengan ingress/egress berbayar. Master key, sid, privk TIDAK PERNAH keluar dari server. Browser hanya memegang kunci per-berkas acak. Storage MEGA (`*.userstorage.mega.co.nz`, http dan https) dan API membalas `Access-Control-Allow-Origin: *` (terverifikasi). Endpoint proxy lama (`POST /upload`, `GET .../download`, `POST /files/zip`) tetap ada sebagai fallback.

### Unggah langsung
- `POST /api/upload/direct/init` body `{account:"auto"|id, folder:"root"|id, name, size}` -> `{sessionId, accountId, accountLabel, uploadUrl, jobId}`. Server memilih akun (routing + kuota + reserve, 507 bila tak muat), memanggil `u`, membuat Job upload (progress dilaporkan browser), menyimpan sesi in-memory TTL 6 jam. `uploadUrl` = URL storage dari `u` (bisa http; gunakan versi https).
- Browser: buat `key` 16 byte acak dan `nonce` 8 byte acak (crypto.getRandomValues), hitung chunk dengan layout MEGA (chunk ke-i untuk i=1..8 berukuran i*128KB, sisanya 1MB, terakhir sisa), CBC-MAC kondisional per chunk lalu AES-CTR (counter = nonce||posisi/16), `POST {uploadUrl}/{posisi}` dengan body terenkripsi. Respons chunk terakhir berisi token selesai (teks base64). Berkas 0 byte: `POST {uploadUrl}/0` body kosong.
- `PATCH /api/upload/direct/{sessionId}` body `{bytesDone}` -> `{ok:true}` (progress berkala maks 1x/detik).
- `POST /api/upload/direct/{sessionId}/complete` body `{completion, key, nonce, mac}` semua base64url (key 16B, nonce 8B, mac 8B) -> `{item: FileItem}`. Server memanggil `p` memakai key gabungan 32B dan master key, menutup Job, `InvalidateQuota`.
- `DELETE /api/upload/direct/{sessionId}` -> `{ok:true}` (batal; job cancelled).

### Unduh langsung
- `GET /api/files/{accountId}/{nodeId}/direct` -> `{url, size, name, key, mime, inlineSafe}`; `key` = kunci gabungan 32B base64url; `url` dari `g` (HTTPS). Browser mengambil rentang dengan `GET {url}/{start}-{end}` (end inklusif), mendekripsi AES-CTR dengan `aesKey = comp[0:16] xor [comp[16:24] || comp[24:32]]`, nonce = `comp[16:24]`, counter mulai `start/16` (start harus kelipatan 16, buang prefix bila tidak). Verifikasi MAC hanya bila baca penuh.
- ZIP: `POST /api/files/zip/plan` body `{items:NodeRef[]}` -> `{entries:[{path, accountId, nodeId, size, url, key}], totalBytes}` (folder rekursif, nama disanitasi). Browser menyusun ZIP (method Store, ZIP64 bila perlu) sambil menstream dan mengunduh via `showSaveFilePicker` bila ada, atau Blob bila total < 1GB; sisanya fallback `POST /api/files/zip` proxy.
- Preview media: Service Worker `/dl-sw.js` mencegat `/__dl/{accountId}/{nodeId}` dan menyajikan 200/206 dengan dekripsi streaming memakai endpoint `direct` di atas.

### Salin/pindah lintas akun tanpa byte lewat mana pun
Server: akun sumber `Export` (command `l`, simpan apakah link sudah ada sebelumnya), akun target `Import` (command `p` dengan node `{t:0, ph, a, k}`; `k` = kunci 32B dienkripsi master key target, `a` = atribut terenkripsi dengan kunci berkas), lalu cabut link sumber hanya bila kita yang membuatnya. Pindah = Import sukses lalu `Trash` sumber. Folder: buat folder rekursif di target, Import file per folder sebagai batch. Jika Import gagal (mis. kuota, rate), fallback stream lama.

## Integration adapter (external apps, bearer token)
Apps outside the dashboard (for example the photo backup app) talk to `/api/integrations/v1/*` with `Authorization: Bearer 9mt_...`. No cookie, no TOTP. Tokens are issued per client by the admin (`POST /api/integrations/clients` body `{name, rootPath?}` -> `{client, token}`, token shown once; `GET` lists; `DELETE /api/integrations/clients/{id}` revokes) or by `go run . integration:create <name> --root=Photos/Phone`. Only the SHA-256 of the token is stored. Each client is confined to its `rootPath` folder and sees only files it uploaded.
- `GET /api/integrations/v1/ping` -> `{client, apiVersion}`
- `POST /api/integrations/v1/files/check` body `{externalIds:[<=500]}` -> `{existing:[...]}`
- `PUT /api/integrations/v1/files/{externalId}?name=&path=&capturedAt=&mimeType=` body = raw bytes with `Content-Length` -> 201 `{file, duplicate:false}`; same `externalId` again -> 200 `{file, duplicate:true}` without re-upload. `externalId` matches `[A-Za-z0-9._-]{1,128}`. Account is chosen by the routing settings; folders under `rootPath/path` are created on demand; a name clash gets `-<externalId prefix>` before the extension.
- `GET /api/integrations/v1/files?limit=&cursor=` -> `{files, nextCursor}` (newest first)
- `GET /api/integrations/v1/files/{externalId}/content` stream with `Range`
- `DELETE /api/integrations/v1/files/{externalId}` -> moves the MEGA node to trash and forgets the mapping

### Integration direct upload (bytes never touch the VPS)
The device holds only a random per-file key; the MEGA master key and sid stay on the server. Same chunk/CBC-MAC/AES-CTR scheme as the browser upload above (`app/lib/mega-crypto.ts`, `direct-upload.ts`).
- `POST /api/integrations/v1/files/{externalId}/init` body `{name, path?, size, capturedAt?, mimeType?}` -> 201 `{duplicate:false, sessionId, uploadUrl, name, expiresAt}`; 200 `{duplicate:true, file}` if already stored; 409 if an upload for the same id is in flight; 507 if no account fits.
- Device encrypts and `POST {uploadUrl}/{offset}` per chunk straight to MEGA storage; the last chunk reply is the completion token.
- `PATCH /api/integrations/v1/uploads/{sessionId}` body `{bytesDone}` -> `{ok:true}` (optional progress)
- `POST /api/integrations/v1/uploads/{sessionId}/complete` body `{completion, key, nonce, mac}` (base64url, 16/8/8 bytes) -> 201 `{file, duplicate:false}`
- `DELETE /api/integrations/v1/uploads/{sessionId}` -> cancel
- `GET /api/integrations/v1/files/{externalId}/direct` -> `{url, size, name, key, mime, inlineSafe}` for direct, device-side decrypted download
`PUT /files/{externalId}` (bytes through the server) stays as a fallback.
