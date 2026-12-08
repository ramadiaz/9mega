package feature_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/tests"
)

type status struct {
	Configured    bool `json:"configured"`
	PendingTOTP   bool `json:"pendingTotp"`
	Authenticated bool `json:"authenticated"`
}

func assertStatus(t *testing.T, client *laraveltest.Client, want status) {
	t.Helper()

	if got := client.GetJSON("/api/auth/status").AssertOK().JSON[status](); got != want {
		t.Fatalf("status = %+v, want %+v", got, want)
	}
}

func TestStatusOfAFreshInstall(t *testing.T) {
	assertStatus(t, tests.New(t), status{})
}

func TestSetupConfirmLoginStatusFlow(t *testing.T) {
	client := tests.New(t)

	res := client.PostJSON("/api/auth/setup", map[string]string{"password": strongPassword}).AssertOK()
	setup := res.JSON[setupResult]()

	if !strings.HasPrefix(setup.QR, "data:image/png;base64,") || len(setup.Secret) != 32 {
		t.Fatalf("unexpected setup payload: qr=%.30s secret=%q", setup.QR, setup.Secret)
	}

	assertStatus(t, client, status{PendingTOTP: true})

	again := client.PostJSON("/api/auth/setup", map[string]string{"password": strongPassword}).AssertOK().JSON[setupResult]()
	if again.Secret != setup.Secret {
		t.Fatal("repeating setup while pending must return the same secret")
	}

	client.PostJSON("/api/auth/setup/confirm", map[string]string{"code": "000000"}).AssertUnauthorized()
	assertStatus(t, client, status{PendingTOTP: true})

	confirm := client.PostJSON("/api/auth/setup/confirm", map[string]string{"code": code(t, client, setup.Secret, 0)}).
		AssertOK().AssertJSON(map[string]bool{"ok": true})

	cookie := confirm.Cookie("mega_session")
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge != 12*60*60 {
		t.Fatalf("session cookie wrong: %+v", cookie)
	}

	assertStatus(t, client, status{Configured: true, Authenticated: true})

	client.PostJSON("/api/auth/setup", map[string]string{"password": strongPassword}).AssertConflict()

	other := client.NewBrowser()
	assertStatus(t, other, status{Configured: true})

	other.Travel(time.Minute)
	other.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": code(t, other, setup.Secret, 0)}).
		AssertOK().AssertJSON(map[string]bool{"ok": true})

	assertStatus(t, other, status{Configured: true, Authenticated: true})
}

func TestSetupRequiresALongPassword(t *testing.T) {
	client := tests.New(t)

	client.PostJSON("/api/auth/setup", map[string]string{"password": "pendek"}).
		AssertUnprocessable().
		AssertJSON(map[string]string{"message": "Password minimal 12 karakter"})

	assertStatus(t, client, status{})
}

func TestLoginRejectsAWrongCodeAndAWrongPassword(t *testing.T) {
	client, secret := configuredAdmin(t)
	guest := client.NewBrowser()
	guest.Travel(time.Minute)

	guest.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": "000000"}).
		AssertUnauthorized().
		AssertJSON(map[string]string{"message": "Password atau kode verifikasi salah"})

	guest.PostJSON("/api/auth/login", map[string]string{"password": "salah-salah-salah", "code": code(t, guest, secret, 0)}).
		AssertUnauthorized()

	assertStatus(t, guest, status{Configured: true})
}

func TestLoginRejectsAReplayedTOTPCode(t *testing.T) {
	client, secret := configuredAdmin(t)
	guest := client.NewBrowser()

	guest.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": code(t, guest, secret, 0)}).
		AssertUnauthorized()

	guest.Travel(time.Minute)
	valid := code(t, guest, secret, 0)

	guest.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": valid}).AssertOK()

	second := guest.NewBrowser()
	second.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": valid}).AssertUnauthorized()
}

func TestLoginIsRateLimitedPerIP(t *testing.T) {
	client, secret := configuredAdmin(t)
	guest := client.NewBrowser().WithIP("203.0.113.9")

	for range 5 {
		guest.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": "000000"}).AssertUnauthorized()
	}

	guest.Travel(time.Minute)
	blocked := guest.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": code(t, guest, secret, 0)}).
		AssertTooManyRequests().
		AssertHeaderPresent("Retry-After")

	if !strings.HasPrefix(blocked.JSON[map[string]string]()["message"], "Terlalu banyak percobaan") {
		t.Fatal("the 429 must carry an Indonesian message")
	}

	elsewhere := client.NewBrowser().WithIP("198.51.100.4")
	elsewhere.Travel(time.Minute)
	elsewhere.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": code(t, elsewhere, secret, 0)}).AssertOK()

	guest.Travel(20 * time.Minute)
	guest.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": code(t, guest, secret, 0)}).AssertOK()
}

func TestLogoutEndsTheSession(t *testing.T) {
	client := signedIn(t)

	client.PostJSON("/api/auth/logout", nil).AssertOK().AssertJSON(map[string]bool{"ok": true})

	assertStatus(t, client, status{Configured: true})
	client.GetJSON("/api/settings").AssertUnauthorized()
}

func TestChangingThePasswordRevokesOtherSessions(t *testing.T) {
	client, secret := configuredAdmin(t)

	second := client.NewBrowser()
	second.Travel(time.Minute)
	second.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": code(t, second, secret, 0)}).AssertOK()
	second.GetJSON("/api/settings").AssertOK()

	const next = "sandi-baru-yang-panjang"

	client.PostJSON("/api/auth/password", map[string]string{"current": "salah-salah-salah", "next": next}).AssertForbidden()
	client.PostJSON("/api/auth/password", map[string]string{"current": strongPassword, "next": "pendek"}).AssertUnprocessable()
	client.PostJSON("/api/auth/password", map[string]string{"current": strongPassword, "next": next}).
		AssertOK().AssertJSON(map[string]bool{"ok": true})

	client.GetJSON("/api/settings").AssertOK()
	second.GetJSON("/api/settings").AssertUnauthorized()

	fresh := client.NewBrowser()
	fresh.Travel(2 * time.Minute)
	fresh.PostJSON("/api/auth/login", map[string]string{"password": strongPassword, "code": code(t, fresh, secret, 0)}).AssertUnauthorized()

	fresh.Travel(2 * time.Minute)
	fresh.PostJSON("/api/auth/login", map[string]string{"password": next, "code": code(t, fresh, secret, 0)}).AssertOK()
}

func TestProtectedRoutesNeedASession(t *testing.T) {
	client := tests.New(t)

	for _, path := range []string{"/api/settings"} {
		client.GetJSON(path).
			AssertUnauthorized().
			AssertJSON(map[string]string{"message": "Sesi berakhir, silakan masuk lagi"})
	}

	client.PutJSON("/api/settings", map[string]any{}).AssertUnauthorized()
	client.PostJSON("/api/auth/logout", nil).AssertUnauthorized()
	client.PostJSON("/api/auth/password", map[string]string{"current": "a", "next": "bbbbbbbbbbbbbbbb"}).AssertUnauthorized()
}

func TestUnknownAPIPathsAreJSON404(t *testing.T) {
	tests.New(t).GetJSON("/api/tidak-ada").AssertNotFound()
}

func TestSameOriginGuardRejectsCrossSiteWrites(t *testing.T) {
	client := signedIn(t)

	body := map[string]any{"routingStrategy": "fill-first", "reserveBytes": 0, "excludedAccountIds": []string{}}

	client.WithHeader("Sec-Fetch-Site", "cross-site").PutJSON("/api/settings", body).
		AssertForbidden().
		AssertJSON(map[string]string{"message": "Permintaan ditolak karena berasal dari situs lain"})

	client.WithHeader("Sec-Fetch-Site", "cross-site").PostJSON("/api/auth/logout", nil).AssertForbidden()
	client.WithHeader("Sec-Fetch-Site", "same-site").PostJSON("/api/auth/logout", nil).AssertForbidden()

	client.WithHeader("Sec-Fetch-Site", "").WithHeader("Origin", "https://jahat.example").PutJSON("/api/settings", body).AssertForbidden()

	client.WithHeader("Sec-Fetch-Site", "cross-site").GetJSON("/api/settings").AssertOK()

	client.PutJSON("/api/settings", body).AssertOK()
}
