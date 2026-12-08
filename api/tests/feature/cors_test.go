package feature_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/tests"
)

const (
	frontend  = "https://9mega.xann.my.id"
	devOrigin = "http://localhost:3002"
	stranger  = "https://evil.xann.my.id"
)

func crossOrigin(t *testing.T, env map[string]string) *laraveltest.Client {
	t.Helper()

	return tests.New(t, laraveltest.Env(env))
}

func withOrigins(t *testing.T) *laraveltest.Client {
	t.Helper()

	return crossOrigin(t, map[string]string{"CORS_ALLOWED_ORIGINS": frontend + "," + devOrigin})
}

func preflight(client *laraveltest.Client, origin string) *webtest.Response {
	request := httptest.NewRequest(http.MethodOptions, "/api/auth/login", nil)
	request.Header.Set("Origin", origin)
	request.Header.Set("Access-Control-Request-Method", "POST")
	request.Header.Set("Access-Control-Request-Headers", "content-type")

	return client.Do(request)
}

func browserFrom(client *laraveltest.Client, origin, site string) *laraveltest.Client {
	return client.NewBrowser().WithHeader("Origin", origin).WithHeader("Sec-Fetch-Site", site)
}

func TestPreflightFromAnAllowedOriginAllowsCredentials(t *testing.T) {
	res := preflight(withOrigins(t), frontend)

	if got := res.Header.Get("Access-Control-Allow-Origin"); got != frontend {
		t.Fatalf("Allow-Origin = %q, want %q", got, frontend)
	}

	if got := res.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Fatalf("Allow-Credentials = %q, want true", got)
	}

	if !strings.Contains(res.Header.Get("Access-Control-Allow-Methods"), "POST") {
		t.Fatalf("Allow-Methods = %q", res.Header.Get("Access-Control-Allow-Methods"))
	}
}

func TestPreflightFromAnUnknownOriginGetsNoAllowHeaders(t *testing.T) {
	res := preflight(withOrigins(t), stranger)

	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Allow-Origin = %q, want empty", got)
	}

	if got := res.Header.Get("Access-Control-Allow-Credentials"); got != "" {
		t.Fatalf("Allow-Credentials = %q, want empty", got)
	}
}

func TestPreflightWithoutConfiguredOriginsNeverAllowsCredentials(t *testing.T) {
	res := preflight(tests.New(t), frontend)

	if got := res.Header.Get("Access-Control-Allow-Credentials"); got != "" {
		t.Fatalf("Allow-Credentials = %q, want empty", got)
	}

	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Allow-Origin = %q, want empty", got)
	}
}

func TestLoginFromAnAllowedOriginPassesSameOriginAndSetsCookie(t *testing.T) {
	client := withOrigins(t)

	admin := browserFrom(client, frontend, "same-site")
	secret := admin.PostJSON("/api/auth/setup", map[string]string{"password": strongPassword}).AssertOK().JSON[setupResult]().Secret

	confirm := admin.PostJSON("/api/auth/setup/confirm", map[string]string{"code": code(t, admin, secret, 0)}).AssertOK()

	cookie := confirm.Cookie("mega_session")
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("session cookie wrong: %+v", cookie)
	}

	guest := browserFrom(client, frontend, "same-site")
	guest.Travel(time.Minute)

	login := guest.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": code(t, guest, secret, 0)}).AssertOK()

	cookie = login.Cookie("mega_session")
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("login cookie wrong: %+v", cookie)
	}
}

func TestMutationsFromUnlistedOriginsAreForbidden(t *testing.T) {
	client := withOrigins(t)
	body := map[string]string{"password": strongPassword}

	browserFrom(client, stranger, "cross-site").PostJSON("/api/auth/setup", body).AssertForbidden()
	browserFrom(client, stranger, "same-site").PostJSON("/api/auth/setup", body).AssertForbidden()
	browserFrom(client, "https://sibling.xann.my.id", "same-site").PostJSON("/api/auth/setup", body).AssertForbidden()
	browserFrom(client, "http://9mega.xann.my.id", "same-site").PostJSON("/api/auth/setup", body).AssertForbidden()
}

func TestSameSiteWithoutAnOriginIsForbidden(t *testing.T) {
	client := withOrigins(t)

	for _, site := range []string{"same-site", "cross-site"} {
		client.NewBrowser().WithHeader("Sec-Fetch-Site", site).
			PostJSON("/api/auth/setup", map[string]string{"password": strongPassword}).AssertForbidden()
	}
}

func TestWithoutConfiguredOriginsOnlySameOriginPasses(t *testing.T) {
	client := tests.New(t)
	body := map[string]string{"password": strongPassword}

	browserFrom(client, frontend, "same-site").PostJSON("/api/auth/setup", body).AssertForbidden()
	client.NewBrowser().WithHeader("Sec-Fetch-Site", "cross-site").PostJSON("/api/auth/setup", body).AssertForbidden()
	client.NewBrowser().PostJSON("/api/auth/setup", body).AssertOK()
}

func attempt(client *laraveltest.Client, ip string, forwarded string) {
	guest := client.NewBrowser().WithIP(ip)
	if forwarded != "" {
		guest = guest.WithHeader("X-Forwarded-For", forwarded)
	}

	guest.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": "000000"})
}

func exhausted(t *testing.T, client *laraveltest.Client, ip, forwarded string) bool {
	t.Helper()

	guest := client.NewBrowser().WithIP(ip)
	if forwarded != "" {
		guest = guest.WithHeader("X-Forwarded-For", forwarded)
	}

	return guest.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": "000000"}).Status == http.StatusTooManyRequests
}

func TestLoginLimitUsesTheClientIPBehindATrustedProxy(t *testing.T) {
	client := crossOrigin(t, map[string]string{"TRUSTED_PROXIES": "10.1.0.0/16"})
	setupAdmin(t, client)

	for range 5 {
		attempt(client, "10.1.0.5", "203.0.113.7")
	}

	if !exhausted(t, client, "10.1.0.5", "203.0.113.7") {
		t.Fatal("the first client must be limited after five failures")
	}

	if exhausted(t, client, "10.1.0.5", "198.51.100.8") {
		t.Fatal("a second client behind the same proxy must not share the bucket")
	}
}

func TestLoginLimitIgnoresForwardedForFromAnUntrustedPeer(t *testing.T) {
	client := crossOrigin(t, map[string]string{"TRUSTED_PROXIES": "10.1.0.0/16"})
	setupAdmin(t, client)

	for i := range 5 {
		attempt(client, "192.0.2.50", "203.0.113."+string(rune('1'+i)))
	}

	if !exhausted(t, client, "192.0.2.50", "203.0.113.99") {
		t.Fatal("spoofed X-Forwarded-For must not give an untrusted peer fresh buckets")
	}
}

func TestLoginLimitWithoutTrustedProxiesIgnoresForwardedFor(t *testing.T) {
	client := tests.New(t)
	setupAdmin(t, client)

	for i := range 5 {
		attempt(client, "192.0.2.60", "203.0.113."+string(rune('1'+i)))
	}

	if !exhausted(t, client, "192.0.2.60", "203.0.113.200") {
		t.Fatal("forwarded headers must be ignored without trusted proxies")
	}
}

func setupAdmin(t *testing.T, client *laraveltest.Client) {
	t.Helper()

	secret := client.PostJSON("/api/auth/setup", map[string]string{"password": strongPassword}).AssertOK().JSON[setupResult]().Secret
	client.PostJSON("/api/auth/setup/confirm", map[string]string{"code": code(t, client, secret, 0)}).AssertOK()
}
