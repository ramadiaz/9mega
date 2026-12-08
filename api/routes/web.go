package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/security"
)

func Web(route *routing.Router, cfg *config.Config) {
	api := route.Prefix("/api").JSON().Middleware(security.SameOrigin{})

	admin.RegisterPublic(api)
	Protected(api)

	api.Fallback(func(*web.Request) *web.Response {
		return web.Abortf(http.StatusNotFound, "Data tidak ditemukan")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
