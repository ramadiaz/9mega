package bootstrap

import (
	"net/http"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/middleware"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/routes"
	"app/services"
)

const SessionCookie = "mega_session"

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:    routes.Web,
			Health: "/up",
		},
		Configure: func(cfg *config.Config, env *config.Env) {
			cfg.Session.Cookie = SessionCookie
			cfg.Session.Lifetime = 12 * time.Hour
			cfg.Session.ExpireOnClose = false
			cfg.Session.HTTPOnly = true
			cfg.Session.SameSite = http.SameSiteStrictMode

			if cfg.App.Env == config.Production {
				cfg.Session.Secure = config.SecureAlways
			}
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Remove(middleware.ValidateCSRFToken{})
			m.Replace(middleware.TrimStrings{Except: []string{"password", "current", "next"}})
			m.Web.Append(auth.Session[models.Admin]{})
		},
		Users: []laravel.UserProvider{laravel.Users[models.Admin](models.Admins{})},

		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}
