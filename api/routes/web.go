package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/security"
)

func Web(origins []string) func(*routing.Router, *config.Config) {
	return func(route *routing.Router, cfg *config.Config) {
		register(route, origins)
	}
}

func register(route *routing.Router, origins []string) {
	api := route.Prefix("/api").JSON().Middleware(security.SameOrigin{Allowed: origins})

	admin.RegisterPublic(api)
	Protected(api)

	api.Fallback(func(*web.Request) *web.Response {
		return web.Abortf(http.StatusNotFound, "Data tidak ditemukan")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
