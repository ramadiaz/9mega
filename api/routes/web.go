package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/handlers/docs"
	"app/handlers/integrations"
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
	docs.Register(api)
	Protected(api)
	integrations.RegisterDevice(api)

	api.Fallback(func(*web.Request) *web.Response {
		return web.Abortf(http.StatusNotFound, "Data not found")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
