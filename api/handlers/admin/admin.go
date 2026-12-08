package admin

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"
	"unicode/utf8"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/support"
	"app/models"
	"app/security"
	"app/services"
)

const (
	MinPasswordLength = 12
	issuer            = "Artemis"
)

var loginLimit = rate.Per(5, 15*time.Minute)

func RegisterPublic(route *routing.Router) {
	route.Get("/auth/status", Status)
	route.Post("/auth/setup", Setup)
	route.Post("/auth/setup/confirm", Confirm)
	route.Post("/auth/login", Login)
}

func RegisterProtected(route *routing.Router) {
	route.Post("/auth/logout", Logout)
	route.Post("/auth/password", Password)
}

type statusResponse struct {
	Configured    bool `json:"configured"`
	PendingTOTP   bool `json:"pendingTotp"`
	Authenticated bool `json:"authenticated"`
}

func Status(r *web.Request) *web.Response {
	admin, found, err := models.FindAdmin(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(statusResponse{
		Configured:    found && admin.TOTPEnabled,
		PendingTOTP:   found && !admin.TOTPEnabled,
		Authenticated: auth.Check(r),
	})
}

type setupRequest struct {
	Password string `json:"password"`
}

type setupResponse struct {
	QR     string `json:"qr"`
	Secret string `json:"secret"`
}

func Setup(r *web.Request) *web.Response {
	body, bad := support.Body[setupRequest](r)
	if bad != nil {
		return bad
	}

	if utf8.RuneCountInString(body.Password) < MinPasswordLength {
		return web.Abortf(http.StatusUnprocessableEntity, "Password minimal %d karakter", MinPasswordLength)
	}

	hashed, err := hash.Make(r, body.Password)
	if err != nil {
		return web.Fail(err)
	}

	keeper := services.From(r).Vault

	admin, found, err := models.FindAdmin(r)
	if err != nil {
		return web.Fail(err)
	}

	var secret string

	switch {
	case found && admin.TOTPEnabled:
		return web.Abortf(http.StatusConflict, "Admin sudah dikonfigurasi")
	case found:
		secret, err = keeper.DecryptString(*admin.TOTPSecret)
		if err != nil {
			return web.Fail(err)
		}

		if err := model.Update(r, &admin, db.Values{"password_hash": hashed}); err != nil {
			return web.Fail(err)
		}
	default:
		secret, err = security.GenerateTOTPSecret()
		if err != nil {
			return web.Fail(err)
		}

		sealed, err := keeper.EncryptString(secret)
		if err != nil {
			return web.Fail(err)
		}

		admin = models.Admin{Email: models.AdminLogin, Password: hashed, TOTPSecret: &sealed}
		if err := model.Create(r, &admin); err != nil {
			return web.Fail(err)
		}
	}

	qr, err := security.QRDataURL(security.OTPAuthURL(issuer, models.AdminLogin, secret))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(setupResponse{QR: qr, Secret: secret})
}

type codeRequest struct {
	Code string `json:"code"`
}

func Confirm(r *web.Request) *web.Response {
	body, bad := support.Body[codeRequest](r)
	if bad != nil {
		return bad
	}

	key := limitKey(r)
	if blocked := throttled(r, key); blocked != nil {
		return blocked
	}

	admin, found, err := models.FindAdmin(r)
	if err != nil {
		return web.Fail(err)
	}

	if !found || admin.TOTPEnabled {
		return web.Abortf(http.StatusConflict, "Tidak ada pengaturan admin yang menunggu konfirmasi")
	}

	step, ok, err := verifyCode(r, admin, body.Code)
	if err != nil {
		return web.Fail(err)
	}

	if !ok {
		return rejected(r, key, "Kode verifikasi salah")
	}

	if err := model.Update(r, &admin, db.Values{"totp_enabled": true, "last_totp_step": step}); err != nil {
		return web.Fail(err)
	}

	if err := auth.Login(r, &admin, false); err != nil {
		return web.Fail(err)
	}

	_ = rate.Clear(r, key)

	return support.OK()
}

type loginRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

const invalidCredentials = "Password atau kode verifikasi salah"

func Login(r *web.Request) *web.Response {
	body, bad := support.Body[loginRequest](r)
	if bad != nil {
		return bad
	}

	key := limitKey(r)
	if blocked := throttled(r, key); blocked != nil {
		return blocked
	}

	admin, err := auth.Validate[models.Admin](r, models.AdminLogin, body.Password)
	if err != nil {
		return web.Fail(err)
	}

	if admin == nil || !admin.TOTPEnabled {
		return rejected(r, key, invalidCredentials)
	}

	step, ok, err := verifyCode(r, *admin, body.Code)
	if err != nil {
		return web.Fail(err)
	}

	if !ok {
		return rejected(r, key, invalidCredentials)
	}

	claimed, err := models.ClaimTOTPStep(r, admin.ID, step)
	if err != nil {
		return web.Fail(err)
	}

	if !claimed {
		return rejected(r, key, invalidCredentials)
	}

	if err := auth.Login(r, admin, false); err != nil {
		return web.Fail(err)
	}

	_ = rate.Clear(r, key)

	return support.OK()
}

func Logout(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}

	return support.OK()
}

type passwordRequest struct {
	Current string `json:"current"`
	Next    string `json:"next"`
}

func Password(r *web.Request) *web.Response {
	body, bad := support.Body[passwordRequest](r)
	if bad != nil {
		return bad
	}

	if utf8.RuneCountInString(body.Next) < MinPasswordLength {
		return web.Abortf(http.StatusUnprocessableEntity, "Password baru minimal %d karakter", MinPasswordLength)
	}

	if !auth.CheckPassword(r, body.Current) {
		return web.Abortf(http.StatusForbidden, "Password saat ini salah")
	}

	if err := auth.UpdatePassword(r, body.Next); err != nil {
		return web.Fail(err)
	}

	return support.OK()
}

func verifyCode(r *web.Request, admin models.Admin, code string) (int64, bool, error) {
	if admin.TOTPSecret == nil {
		return 0, false, nil
	}

	secret, err := services.From(r).Vault.DecryptString(*admin.TOTPSecret)
	if err != nil {
		return 0, false, err
	}

	step, ok := security.VerifyTOTP(secret, code, date.Now(r), admin.LastTOTPStep)

	return step, ok, nil
}

func limitKey(r *web.Request) string {
	return "admin-login:" + r.IP()
}

func throttled(r *web.Request, key string) *web.Response {
	_, err := rate.Check(r, key, loginLimit)
	if err == nil {
		return nil
	}

	tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err)
	if !ok {
		return web.Fail(err)
	}

	seconds := max(int(math.Ceil(tooMany.RetryAfter.Seconds())), 1)
	minutes := (seconds + 59) / 60

	return web.Abortf(http.StatusTooManyRequests, "Terlalu banyak percobaan, coba lagi dalam %d menit", minutes).
		WithHeader("Retry-After", fmt.Sprint(seconds))
}

func rejected(r *web.Request, key, message string) *web.Response {
	if err := rate.Hit(r, key, loginLimit); err != nil {
		return web.Fail(err)
	}

	return web.Abortf(http.StatusUnauthorized, "%s", message)
}
