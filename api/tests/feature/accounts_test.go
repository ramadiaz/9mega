package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/mega"
	"app/testsupport"
)

type fleet struct {
	client *laraveltest.Client
	dialer *testsupport.Dialer
}

func signedInWithDialer(t *testing.T) fleet {
	t.Helper()

	dialer := testsupport.NewDialer()

	client, _ := configuredAdminWith(t, testsupport.WithDialer(dialer))

	return fleet{client: client, dialer: dialer}
}

func (f fleet) add(t *testing.T, email, handle, label string) *testsupport.Client {
	t.Helper()

	mega := f.dialer.AddAccount(email, "rahasia", handle)

	f.client.PostJSON("/api/accounts", map[string]string{"email": email, "password": "rahasia", "label": label}).
		AssertOK().AssertJSON(map[string]string{"id": handle})

	return mega
}

func TestAccountsRequireSession(t *testing.T) {
	client := signedInWithDialer(t).client

	guest := client.NewBrowser()

	guest.GetJSON("/api/accounts").AssertUnauthorized()
	guest.GetJSON("/api/overview").AssertUnauthorized()
	guest.GetJSON("/api/files").AssertUnauthorized()
	guest.GetJSON("/api/files/search?q=a").AssertUnauthorized()
	guest.PostJSON("/api/trash/empty", map[string]string{}).AssertUnauthorized()
}

func TestAccountsCreateListRenameDelete(t *testing.T) {
	f := signedInWithDialer(t)

	f.client.GetJSON("/api/accounts").AssertOK().AssertExactJSON(map[string]any{"accounts": []any{}})

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")
	alpha.AddFile("", "a.txt", make([]byte, 100), 0)

	f.client.GetJSON("/api/accounts").AssertOK().
		AssertJSONCount("accounts", 1).
		AssertJSONPath("accounts.0.id", "h-alpha").
		AssertJSONPath("accounts.0.email", "alpha@example.com").
		AssertJSONPath("accounts.0.label", "Alpha").
		AssertJSONPath("accounts.0.status", "ready").
		AssertJSONPath("accounts.0.planName", "Free").
		AssertJSONPath("accounts.0.spaceUsed", 100).
		AssertJSONPath("accounts.0.spaceTotal", 20<<30).
		AssertJSONMissingPath("accounts.0.message")

	f.client.PatchJSON("/api/accounts/h-alpha", map[string]string{"label": "  Utama  "}).AssertOK().AssertJSON(map[string]bool{"ok": true})
	f.client.GetJSON("/api/accounts").AssertOK().AssertJSONPath("accounts.0.label", "Utama")

	f.client.PatchJSON("/api/accounts/h-alpha", map[string]string{"label": "  "}).AssertUnprocessable().
		AssertJSON(map[string]string{"message": "Label cannot be empty"})
	f.client.PatchJSON("/api/accounts/nope", map[string]string{"label": "x"}).AssertNotFound()

	f.client.DeleteJSON("/api/accounts/h-alpha").AssertOK().AssertJSON(map[string]bool{"ok": true})
	f.client.GetJSON("/api/accounts").AssertOK().AssertJSONCount("accounts", 0)
	f.client.DeleteJSON("/api/accounts/h-alpha").AssertNotFound()
	f.client.AssertDatabaseCount("mega_accounts", 0)

	if !alpha.Closed() {
		t.Fatal("client was not closed on removal")
	}
}

func TestAccountsCreateErrors(t *testing.T) {
	f := signedInWithDialer(t)

	f.dialer.AddAccount("alpha@example.com", "rahasia", "h-alpha")
	f.dialer.AddAccount("guarded@example.com", "rahasia", "h-guarded")
	f.dialer.RequireSecondFactor("guarded@example.com", "123456")

	cases := []struct {
		name   string
		body   map[string]string
		status int
		want   string
	}{
		{"invalid email", map[string]string{"email": "bukan-email", "password": "x"}, 422, "Invalid MEGA email"},
		{"missing password", map[string]string{"email": "alpha@example.com"}, 422, "Password MEGA wajib diisi"},
		{"wrong password", map[string]string{"email": "alpha@example.com", "password": "salah"}, 422, "Incorrect MEGA email or password"},
		{"factor required", map[string]string{"email": "guarded@example.com", "password": "rahasia"}, 422, "Two-step verification code required"},
		{"wrong factor", map[string]string{"email": "guarded@example.com", "password": "rahasia", "secondFactorCode": "000000"}, 422, "Incorrect MEGA email or password"},
	}

	for _, c := range cases {
		f.client.PostJSON("/api/accounts", c.body).AssertStatus(c.status).AssertJSON(map[string]string{"message": c.want})
	}

	f.client.AssertDatabaseCount("mega_accounts", 0)

	f.client.PostJSON("/api/accounts", map[string]string{
		"email": "guarded@example.com", "password": "rahasia", "label": "Dua", "secondFactorCode": "123456",
	}).AssertOK().AssertJSON(map[string]string{"id": "h-guarded"})

	f.client.PostJSON("/api/accounts", map[string]string{"email": "guarded@example.com", "password": "rahasia", "secondFactorCode": "123456"}).
		AssertConflict().AssertJSON(map[string]string{"message": "This MEGA account has already been added"})

	f.client.AssertDatabaseCount("mega_accounts", 1)
}

func TestAccountsExpiredSessionAndRelogin(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")
	f.add(t, "beta@example.com", "h-beta", "Beta")

	alpha.FailWith(testsupport.ErrExpiredSession)
	f.client.PostJSON("/api/trash/empty", map[string]string{}).AssertOK()

	f.client.GetJSON("/api/accounts").AssertOK().
		AssertJSONCount("accounts", 2).
		AssertJSONPath("accounts.0.status", "error").
		AssertJSONPath("accounts.0.message", "MEGA session expired, sign in to this account again").
		AssertJSONMissingPath("accounts.0.spaceUsed").
		AssertJSONPath("accounts.1.status", "ready")

	f.client.PostJSON("/api/accounts/h-alpha/relogin", map[string]string{"password": "salah"}).AssertUnprocessable().
		AssertJSON(map[string]string{"message": "Incorrect MEGA email or password"})
	f.client.PostJSON("/api/accounts/h-alpha/relogin", map[string]string{}).AssertUnprocessable().
		AssertJSON(map[string]string{"message": "Password MEGA wajib diisi"})
	f.client.PostJSON("/api/accounts/nope/relogin", map[string]string{"password": "rahasia"}).AssertNotFound()

	f.client.PostJSON("/api/accounts/h-alpha/relogin", map[string]string{"password": "rahasia"}).AssertOK().AssertJSON(map[string]bool{"ok": true})

	f.client.GetJSON("/api/accounts").AssertOK().
		AssertJSONPath("accounts.0.status", "ready").
		AssertJSONMissingPath("accounts.0.message")
}

func TestOverviewTotalsAndKinds(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")
	beta := f.add(t, "beta@example.com", "h-beta", "Beta")
	broken := f.add(t, "gamma@example.com", "h-gamma", "Gamma")

	folder := alpha.AddFolder("", "Docs")
	alpha.AddFile(folder, "laporan.pdf", make([]byte, 1000), 1_800_000_010)
	alpha.AddFile("", "foto.jpg", make([]byte, 500), 1_800_000_020)
	alpha.AddFile("", "lagu.mp3", make([]byte, 300), 1_800_000_030)
	deleted := alpha.AddFile("", "buang.zip", make([]byte, 9999), 1_800_000_040)
	beta.AddFile("", "film.mp4", make([]byte, 4000), 1_800_000_050)
	beta.AddFile("", "catatan", make([]byte, 7), 1_800_000_060)
	broken.AddFile("", "hilang.txt", make([]byte, 1), 1_800_000_070)

	f.client.DeleteJSON("/api/files/h-alpha/" + deleted).AssertOK()

	alpha.SetQuota(mega.Quota{Plan: "Pro I", SpaceUsed: 2000, SpaceTotal: 10000})
	beta.SetQuota(mega.Quota{Plan: "Free", SpaceUsed: 500, SpaceTotal: 5000})
	broken.FailWith(testsupport.ErrExpiredSession)

	body := f.client.GetJSON("/api/overview").AssertOK().
		AssertJSONCount("accounts", 3).
		AssertJSONPath("totals.used", 2500).
		AssertJSONPath("totals.total", 15000).
		AssertJSONPath("totals.free", 12500).
		AssertJSONPath("totals.accountCount", 3).
		AssertJSONPath("totals.readyCount", 2).
		AssertJSONCount("kindBreakdown", 8).
		AssertJSONCount("recent", 5).
		AssertJSONPath("recent.0.name", "catatan").
		AssertJSONPath("recent.1.name", "film.mp4").
		AssertJSONPath("recent.4.name", "laporan.pdf")

	kinds := map[string][2]int{}

	for _, entry := range body.JSON[struct {
		KindBreakdown []struct {
			Kind  string `json:"kind"`
			Bytes int    `json:"bytes"`
			Count int    `json:"count"`
		} `json:"kindBreakdown"`
	}]().KindBreakdown {
		kinds[entry.Kind] = [2]int{entry.Bytes, entry.Count}
	}

	want := map[string][2]int{
		"folder":   {0, 1},
		"image":    {500, 1},
		"video":    {4000, 1},
		"audio":    {300, 1},
		"document": {1000, 1},
		"archive":  {0, 0},
		"code":     {0, 0},
		"other":    {7, 1},
	}

	for kind, expected := range want {
		if kinds[kind] != expected {
			t.Errorf("kind %s = %v, want %v", kind, kinds[kind], expected)
		}
	}
}
