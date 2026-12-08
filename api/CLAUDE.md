# 9mega API

Laravel Go API murni (tanpa frontend). Kontrak: `../CONTRACT.md`, tipe respons: `../app/lib/types.ts`.

- Tanpa komentar di kode, nama Inggris, pesan ke user Indonesia.
- Route baru: tambahkan fungsi `Register(protected *routing.Router)` ke `routes/registry.go`.
- Jangan login ke MEGA asli di tes; pakai `testsupport/fakemega.go`.
- Verifikasi: `go build ./... && go vet ./... && gofmt -l . && go test -race ./...`
- Docs framework: `/Users/xanny/go/pkg/mod/go.laravel.com@v0.2.0/docs/`
