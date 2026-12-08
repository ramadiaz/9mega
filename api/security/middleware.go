package security

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/web"
)

const (
	SessionExpiredMessage = "Session expired, please sign in again"
	CrossOriginMessage    = "Request rejected because it came from another site"
)

type RequireAdmin struct{}

func (RequireAdmin) Handle(r *web.Request, next web.Next) *web.Response {
	if !auth.Check(r) {
		return web.Abortf(http.StatusUnauthorized, SessionExpiredMessage)
	}

	return next(r)
}

type SameOrigin struct {
	Allowed []string
}

func (m SameOrigin) Handle(r *web.Request, next web.Next) *web.Response {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return next(r)
	}

	if !m.permits(r) {
		return web.Abortf(http.StatusForbidden, CrossOriginMessage)
	}

	return next(r)
}

func (m SameOrigin) permits(r *web.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		switch r.Header.Get("Sec-Fetch-Site") {
		case "", "same-origin", "none":
			return true
		}

		return false
	}

	normalized, err := NormalizeOrigin(origin)
	if err != nil {
		return false
	}

	for _, allowed := range m.Allowed {
		if allowed == normalized {
			return true
		}
	}

	parsed, err := url.Parse(normalized)
	if err != nil {
		return false
	}

	for _, host := range []string{r.Host, r.Header.Get("X-Forwarded-Host")} {
		if host != "" && strings.EqualFold(parsed.Host, host) {
			return true
		}
	}

	return false
}

func NormalizeOrigin(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("%q isn't a valid origin", raw)
	}

	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" || parsed.User != nil ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%q isn't an origin like https://example.com", raw)
	}

	return scheme + "://" + strings.ToLower(parsed.Host), nil
}

func ParseOrigins(raw string) ([]string, error) {
	var origins []string

	for item := range strings.SplitSeq(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}

		origin, err := NormalizeOrigin(item)
		if err != nil {
			return nil, err
		}

		origins = append(origins, origin)
	}

	return origins, nil
}
