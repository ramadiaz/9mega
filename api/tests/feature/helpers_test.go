package feature_test

import (
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/security"
	"app/tests"
)

const strongPassword = "kata-sandi-panjang-123"

type setupResult struct {
	QR     string `json:"qr"`
	Secret string `json:"secret"`
}

func code(t *testing.T, client *laraveltest.Client, secret string, offset time.Duration) string {
	t.Helper()

	value, err := security.TOTPAt(secret, client.Now().Add(offset))
	if err != nil {
		t.Fatal(err)
	}

	return value
}

func configuredAdmin(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t)

	res := client.PostJSON("/api/auth/setup", map[string]string{"password": strongPassword}).AssertOK()
	secret := res.JSON[setupResult]().Secret

	client.PostJSON("/api/auth/setup/confirm", map[string]string{"code": code(t, client, secret, 0)}).AssertOK()

	return client, secret
}

func signedIn(t *testing.T) *laraveltest.Client {
	t.Helper()

	client, _ := configuredAdmin(t)

	return client
}
