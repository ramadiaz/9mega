package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/tests"
)

func configuredAdminWith(t *testing.T, with ...laraveltest.Option) (*laraveltest.Client, string) {
	t.Helper()

	client := tests.New(t, with...)

	res := client.PostJSON("/api/auth/setup", map[string]string{"password": strongPassword}).AssertOK()
	secret := res.JSON[setupResult]().Secret

	client.PostJSON("/api/auth/setup/confirm", map[string]string{"code": code(t, client, secret, 0)}).AssertOK()

	return client, secret
}
