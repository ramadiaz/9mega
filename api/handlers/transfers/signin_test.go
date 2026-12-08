package transfers_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/security"
	"app/tests"
)

type setupResult struct {
	Secret string `json:"secret"`
}

func signedIn(t *testing.T) *laraveltest.Client {
	t.Helper()

	client := tests.New(t)

	res := client.PostJSON("/api/auth/setup", map[string]string{"password": "kata-sandi-panjang-123"}).AssertOK()

	code, err := security.TOTPAt(res.JSON[setupResult]().Secret, client.Now())
	if err != nil {
		t.Fatal(err)
	}

	client.PostJSON("/api/auth/setup/confirm", map[string]string{"code": code}).AssertOK()

	return client
}
