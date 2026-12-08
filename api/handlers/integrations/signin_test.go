package integrations_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/security"
	"app/tests"
	"app/testsupport"
)

type setupResult struct {
	Secret string `json:"secret"`
}

type issued struct {
	Client struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		RootPath string `json:"rootPath"`
	} `json:"client"`
	Token string `json:"token"`
}

type harness struct {
	admin  *laraveltest.Client
	device *laraveltest.Client
	other  *laraveltest.Client
	alpha  *testsupport.Client
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	dialer := testsupport.NewDialer()
	alpha := dialer.AddAccount("alpha@example.com", "rahasia", "h-alpha")

	admin := tests.New(t, testsupport.WithDialer(dialer))

	res := admin.PostJSON("/api/auth/setup", map[string]string{"password": "kata-sandi-panjang-123"}).AssertOK()

	code, err := security.TOTPAt(res.JSON[setupResult]().Secret, admin.Now())
	if err != nil {
		t.Fatal(err)
	}

	admin.PostJSON("/api/auth/setup/confirm", map[string]string{"code": code}).AssertOK()
	admin.PostJSON("/api/accounts", map[string]string{"email": "alpha@example.com", "password": "rahasia", "label": "Alpha"}).AssertOK()

	first := admin.PostJSON("/api/integrations/clients", map[string]string{"name": "Photos", "rootPath": "Photos/Phone"}).AssertCreated().JSON[issued]()
	second := admin.PostJSON("/api/integrations/clients", map[string]string{"name": "Other"}).AssertCreated().JSON[issued]()

	return &harness{
		admin:  admin,
		device: admin.NewBrowser().WithToken(first.Token),
		other:  admin.NewBrowser().WithToken(second.Token),
		alpha:  alpha,
	}
}
