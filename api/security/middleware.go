package security

import (
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/web"
)

const (
	SessionExpiredMessage = "Sesi berakhir, silakan masuk lagi"
	CrossOriginMessage    = "Permintaan ditolak karena berasal dari situs lain"
)

type RequireAdmin struct{}

func (RequireAdmin) Handle(r *web.Request, next web.Next) *web.Response {
	if !auth.Check(r) {
		return web.Abortf(http.StatusUnauthorized, SessionExpiredMessage)
	}

	return next(r)
}

type SameOrigin struct{}

func (SameOrigin) Handle(r *web.Request, next web.Next) *web.Response {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return next(r)
	}

	if !fromSameOrigin(r) {
		return web.Abortf(http.StatusForbidden, CrossOriginMessage)
	}

	return next(r)
}

func fromSameOrigin(r *web.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin" || site == "none"
	}

	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}

	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}

	for _, host := range []string{r.Host, r.Header.Get("X-Forwarded-Host")} {
		if host != "" && strings.EqualFold(parsed.Host, host) {
			return true
		}
	}

	return false
}
