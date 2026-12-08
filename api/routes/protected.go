package routes

import (
	"go.laravel.com/routing"

	"app/handlers/admin"
	"app/handlers/settings"
	"app/security"
)

func Protected(route *routing.Router) *routing.Router {
	protected := route.Middleware(security.RequireAdmin{})

	admin.RegisterProtected(protected)
	settings.Register(protected)

	for _, register := range Registrars {
		register(protected)
	}

	return protected
}
