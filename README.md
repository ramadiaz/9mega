<p align="center">
  <img src="app/public/icons/icon-512.png" alt="9mega icon" width="160" />
</p>

<h1 align="center">9mega</h1>

<p align="center">
  One dashboard for all your MEGA.nz accounts. Browse them as a single tree, upload to whichever account has room, and move files between accounts without downloading them.
</p>

<p align="center">
  <a href="https://nextjs.org/"><img src="https://img.shields.io/badge/Next.js-16.5-000000?style=flat-square&logo=nextdotjs&logoColor=white" alt="Next.js" /></a>
  <a href="https://react.dev/"><img src="https://img.shields.io/badge/React-19.3-149ECA?style=flat-square&logo=react&logoColor=white" alt="React" /></a>
  <a href="https://www.typescriptlang.org/"><img src="https://img.shields.io/badge/TypeScript-5.9-3178C6?style=flat-square&logo=typescript&logoColor=white" alt="TypeScript" /></a>
  <a href="https://tailwindcss.com/"><img src="https://img.shields.io/badge/Tailwind_CSS-4.3-06B6D4?style=flat-square&logo=tailwindcss&logoColor=white" alt="Tailwind CSS" /></a>
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go" /></a>
  <a href="https://www.postgresql.org/"><img src="https://img.shields.io/badge/PostgreSQL-18-4169E1?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL" /></a>
  <a href="https://pages.cloudflare.com/"><img src="https://img.shields.io/badge/Cloudflare_Pages-static-F38020?style=flat-square&logo=cloudflare&logoColor=white" alt="Cloudflare Pages" /></a>
  <a href="https://www.docker.com/"><img src="https://img.shields.io/badge/Docker-ready-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker" /></a>
</p>

MEGA gives each free account a small quota, so a handful of accounts quickly turns into a handful of separate browser tabs. 9mega signs in to all of them once, merges their file trees into one view and picks the right account for every upload. The UI follows a flat, dithered Artemis theme.

File bytes never pass through your server. Uploads and downloads go straight between the browser and MEGA, so a small VPS and a thin uplink are enough.

## Features

| Area | What it does |
| --- | --- |
| Files | One merged tree across every account. Search, sort, grid and list views, rename, favorite, move to trash, restore |
| Upload | Auto-routing to the account with the most free space, or pick one. Encrypted in the browser and sent directly to MEGA, with live progress |
| Download | Direct download and preview (images, PDF, audio, video with seeking) through a Service Worker |
| ZIP | Select files or folders across accounts and stream one ZIP to disk, built in the browser |
| Copy and move | Between accounts through MEGA import links. No bytes touch your server or your browser |
| Sharing | Create and revoke public links for files and folders |
| Transfers | Background jobs with live progress over Server-Sent Events |
| Trash | Restore to the original folder, or empty per account |
| Accounts | Add, rename, re-login and remove accounts. Quota per account on the dashboard |
| Admin | Single admin with password and TOTP, login rate limit, same-origin guard on every write |

## How it works

```
Browser (static site)  ──JSON + cookie──▶  Go API  ──MEGA protocol──▶  MEGA
        │                                                              ▲
        └────────────── encrypted file bytes, direct ──────────────────┘
```

- The API holds the MEGA sessions. It stores only the encrypted session blob (AES-GCM, key from `MEGA_VAULT_KEY`), never an account password.
- The browser never receives a session id, master key or private key. For uploads it generates a random per-file key. For downloads the API hands over the file URL and that file's key only.
- Cross-account copy uses export link plus import, so MEGA moves the data itself.
- Sessions are restored instead of logging in again, which avoids MEGA's `ETOOMANY` block.

## Requirements

- Go 1.27 or newer
- Node.js 22 or newer (24 recommended)
- PostgreSQL 14 or newer
- One or more MEGA accounts

## Run locally

```sh
git clone https://github.com/ramadiaz/9mega.git
cd 9mega
```

API:

```sh
cd api
cp .env.example .env
go run . key:generate
go run . migrate
go run . serve
```

Set `DATABASE_URL` and `MEGA_VAULT_KEY` (`openssl rand -base64 32`) in `.env` first. Set `SERVER_PORT=8787` to match the dev proxy in `app/next.config.ts`.

App:

```sh
cd app
npm install
npm run dev
```

In development the app proxies `/api/*` to `http://127.0.0.1:8787`, so the browser sees one origin. Open the app, create the admin account, scan the TOTP QR code and add your MEGA accounts.

| Script | Purpose |
| --- | --- |
| `npm run dev` | Start the app with hot reload |
| `npm run build:pages` | Static export into `out/` for Cloudflare Pages |
| `npm test` | Crypto, ZIP, `apiUrl` and `_headers` tests |
| `go test -race ./...` | API test suite (uses a fake MEGA, never the real one) |

## Deploy

Frontend on Cloudflare Pages, API in Docker behind your reverse proxy. The two should share a registrable domain, for example `9mega.example.com` and `api-9mega.example.com`, because the session cookie is `SameSite=Strict`.

### API

```sh
cd api
cp .env.production.example .env
docker compose -f docker-compose.prod.yaml build
docker compose -f docker-compose.prod.yaml run --rm 9mega-api ./app migrate --force
docker compose -f docker-compose.prod.yaml up -d
```

The container runs as a non-root user with a read-only filesystem, dropped capabilities and a 256 MB limit. It joins an external Docker network named `shared-db` so the proxy can reach it by container name. Rename the network in the compose file if yours differs.

| Variable | Purpose |
| --- | --- |
| `APP_ENV` | `production` turns on `Secure` cookies |
| `APP_KEY` | Generate with `./app key:generate --show` |
| `APP_URL` | Public HTTPS URL of the API |
| `DATABASE_URL` | PostgreSQL connection string |
| `MEGA_VAULT_KEY` | Base64 32-byte key that encrypts stored MEGA sessions. Losing it means re-adding every account |
| `CORS_ALLOWED_ORIGINS` | Comma-separated frontend origins, exact match, for example `https://9mega.example.com` |
| `TRUSTED_PROXIES` | CIDR of your reverse proxy, for example `172.18.0.0/16`, so client IPs and HTTPS are detected correctly |

Reverse proxy: forward the API host to `9mega-api:8080` and paste `deploy/nginx-proxy-manager-advanced.conf` into the advanced tab. It turns off buffering, removes the body size limit and raises timeouts, which the event stream and proxy fallbacks need. Do not add `proxy_http_version` there: Nginx Proxy Manager already emits it and a duplicate breaks the generated config. Health check path: `/up`.

### Frontend

Create a Cloudflare Pages project from this repository:

| Setting | Value |
| --- | --- |
| Root directory | `app` |
| Build command | `npm run build:pages` |
| Build output directory | `out` |
| Environment variable | `NEXT_PUBLIC_API_URL=https://api-9mega.example.com` |

Or deploy from your machine:

```sh
cd app
NEXT_PUBLIC_API_URL=https://api-9mega.example.com npm run build:pages
npx wrangler pages deploy out --project-name 9mega
```

The build writes a `_headers` file with a Content-Security-Policy computed from `NEXT_PUBLIC_API_URL`, so the policy always matches the API you deploy against.

## Project layout

```
api/            Go API (Laravel Go): MEGA client, vault, pool, transfers, handlers
  mega/         MEGA protocol client
  pool/         Account pool and upload routing
  vault/        Session encryption
  security/     TOTP, rate limit, same-origin guard
  handlers/     HTTP handlers per domain
  tests/        Feature tests and the fake MEGA server
app/            Next.js UI, exported as a static site
  lib/          API client, browser-side MEGA crypto, direct upload and ZIP
  components/   Shell, design system, file views
  public/       Artemis art, icons, download Service Worker
deploy/         Reverse proxy snippet
CONTRACT.md     API contract between app and api
```

## Tech stack

| Layer | Library |
| --- | --- |
| UI | [Next.js](https://nextjs.org/) 16.5, [React](https://react.dev/) 19.3, [TypeScript](https://www.typescriptlang.org/) 5.9 |
| Styling | [Tailwind CSS](https://tailwindcss.com/) 4.3, [Tabler Icons](https://tabler.io/icons) 3.55 |
| API | Go 1.27 on [Laravel Go](https://laravel.com/) 0.2 |
| Database | PostgreSQL 18 |
| Hosting | Cloudflare Pages for the UI, Docker for the API |

## Privacy and safety

- MEGA passwords are used once to sign in and are never stored. Only the encrypted session is kept.
- The API never sends MEGA session secrets to the browser.
- Every write request must come from an allowed origin and carry the session cookie. Login is rate limited and protected by TOTP.
- Destructive actions (delete, empty trash, remove account) ask for confirmation first.
- The repository contains no credentials. Test fixtures generate their keys at runtime. `.gitignore` excludes `.env*` except the examples.

## Limitations

- Large uploads and downloads depend on the browser. Browsers with `showSaveFilePicker` stream a ZIP straight to disk. Others fall back to building the ZIP in memory, so very large archives need a Chromium based browser.
- MEGA applies its own transfer quota per IP or account. Direct transfers count against the client, not the server.
- This is an unofficial tool and is not affiliated with MEGA Limited.

## Credits

MEGA is a trademark of Mega Limited. Protocol details come from the public [MEGA webclient](https://github.com/meganz/webclient) and [SDK](https://github.com/meganz/sdk).
