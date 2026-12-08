package bootstrap

import (
	"net/http"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/routes"
	"app/security"
	"app/services"
)

const SessionCookie = "mega_session"

func Options() laravel.Options {
	var origins, proxies []string

	return laravel.Options{
		Routes: laravel.Routes{
			Web: func(route *routing.Router, cfg *config.Config) {
				routes.Web(origins)(route, cfg)
			},
			Health: "/up",
		},
		Configure: func(cfg *config.Config, env *config.Env) {
			origins = env.Value("CORS_ALLOWED_ORIGINS", []string(nil), security.ParseOrigins)
			proxies = env.Value("TRUSTED_PROXIES", []string(nil), parseProxies)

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
			m.Proxies = proxies
			m.Remove(middleware.ValidateCSRFToken{})
			if len(origins) == 0 {
				m.Remove(middleware.HandleCORS{})
			} else {
				m.Replace(middleware.HandleCORS{
					Paths:            []string{"api/*"},
					AllowedOrigins:   origins,
					AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
					AllowedHeaders:   []string{"Content-Type", "Accept", "X-Requested-With"},
					ExposedHeaders:   []string{"Content-Disposition", "Content-Range", "Retry-After"},
					AllowCredentials: true,
					MaxAge:           time.Hour,
				})
			}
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

func parseProxies(raw string) ([]string, error) {
	var entries []string

	for item := range strings.SplitSeq(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			entries = append(entries, item)
		}
	}

	if _, err := web.ParseProxies(entries...); err != nil {
		return nil, err
	}

	return entries, nil
}
