package docs

import (
	_ "embed"

	"go.laravel.com/routing"
	"go.laravel.com/web"
)

//go:embed page.html
var page string

func Register(api *routing.Router) {
	api.Get("/docs", Show)
}

func Show(*web.Request) *web.Response {
	return web.HTML(page).
		WithHeader("Cache-Control", "no-cache").
		WithHeader("X-Content-Type-Options", "nosniff").
		WithHeader("Referrer-Policy", "no-referrer").
		WithHeader("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
}
