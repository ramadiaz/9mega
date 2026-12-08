package feature_test

import (
	"net/url"
	"testing"

	"app/testsupport"
)

type crumbJSON struct {
	AccountID *string `json:"accountId"`
	FolderID  *string `json:"folderId"`
	Name      string  `json:"name"`
}

type itemJSON struct {
	ID           string  `json:"id"`
	AccountID    string  `json:"accountId"`
	AccountLabel string  `json:"accountLabel"`
	Name         string  `json:"name"`
	Directory    bool    `json:"directory"`
	Kind         string  `json:"kind"`
	Size         *int64  `json:"size"`
	Timestamp    *int64  `json:"timestamp"`
	Favorite     bool    `json:"favorite"`
	Shared       bool    `json:"shared"`
	ParentID     *string `json:"parentId"`
}

type listJSON struct {
	Items []itemJSON  `json:"items"`
	Path  []crumbJSON `json:"path"`
}

func names(items []itemJSON) []string {
	result := make([]string, len(items))
	for index, item := range items {
		result[index] = item.Name
	}

	return result
}

func equal(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}

	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}

	return true
}

func expectNames(t *testing.T, label string, items []itemJSON, want ...string) {
	t.Helper()

	if want == nil {
		want = []string{}
	}

	if got := names(items); !equal(got, want) {
		t.Fatalf("%s = %v, want %v", label, got, want)
	}
}

func list(t *testing.T, f fleet, query string) listJSON {
	t.Helper()

	return f.client.GetJSON("/api/files?" + query).AssertOK().JSON[listJSON]()
}

func TestFilesBrowseRootMergedAndNatural(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")
	beta := f.add(t, "beta@example.com", "h-beta", "Beta")
	broken := f.add(t, "gamma@example.com", "h-gamma", "Gamma")

	alpha.AddFolder("", "zeta")
	alpha.AddFile("", "file10.txt", []byte("0123456789"), 100)
	alpha.AddFile("", "file2.txt", []byte("ab"), 101)
	alpha.AddFile("", "Banana.png", nil, 102)
	beta.AddFolder("", "Apel")
	beta.AddFile("", "apple.md", []byte("x"), 103)
	nested := beta.AddFolder("", "ignored")
	beta.AddFile(nested, "dalam.txt", nil, 104)
	broken.AddFile("", "gagal.txt", nil, 105)
	broken.FailWith(testsupport.ErrExpiredSession)

	result := list(t, f, "view=browse")

	expectNames(t, "root", result.Items, "Apel", "ignored", "zeta", "apple.md", "Banana.png", "file2.txt", "file10.txt")

	if len(result.Path) != 1 || result.Path[0].AccountID != nil || result.Path[0].FolderID != nil || result.Path[0].Name != "Semua akun" {
		t.Fatalf("path = %+v", result.Path)
	}

	first := result.Items[0]
	if first.AccountID != "h-beta" || first.AccountLabel != "Beta" || !first.Directory || first.Kind != "folder" || first.Size != nil || first.ParentID != nil || first.Timestamp == nil {
		t.Fatalf("folder item = %+v", first)
	}

	file := result.Items[6]
	if file.Size == nil || *file.Size != 10 || file.Kind != "document" || file.Directory {
		t.Fatalf("file item = %+v", file)
	}

	defaulted := f.client.GetJSON("/api/files").AssertOK().JSON[listJSON]()
	expectNames(t, "default view", defaulted.Items, "Apel", "ignored", "zeta", "apple.md", "Banana.png", "file2.txt", "file10.txt")

	f.client.GetJSON("/api/files?view=aneh").AssertUnprocessable()
}

func TestFilesBrowseNestedBreadcrumb(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")

	top := alpha.AddFolder("", "Proyek")
	mid := alpha.AddFolder(top, "2026")
	alpha.AddFile(mid, "b.txt", nil, 1)
	alpha.AddFile(mid, "a.txt", nil, 2)
	leaf := alpha.AddFolder(mid, "Final")

	root := list(t, f, "view=browse&account=h-alpha")
	expectNames(t, "account root", root.Items, "Proyek")

	if len(root.Path) != 2 || root.Path[1].Name != "Alpha" || *root.Path[1].AccountID != "h-alpha" || root.Path[1].FolderID != nil {
		t.Fatalf("root path = %+v", root.Path)
	}

	nested := list(t, f, "view=browse&account=h-alpha&folder="+url.QueryEscape(leaf))

	if len(nested.Path) != 5 {
		t.Fatalf("path = %+v", nested.Path)
	}

	wantNames := []string{"Semua akun", "Alpha", "Proyek", "2026", "Final"}
	for index, crumb := range nested.Path {
		if crumb.Name != wantNames[index] {
			t.Fatalf("crumb %d = %+v", index, crumb)
		}
	}

	if nested.Path[3].FolderID == nil || *nested.Path[3].FolderID != mid || *nested.Path[3].AccountID != "h-alpha" {
		t.Fatalf("crumb ids = %+v", nested.Path[3])
	}

	inside := list(t, f, "view=browse&account=h-alpha&folder="+url.QueryEscape(mid))
	expectNames(t, "inside", inside.Items, "Final", "a.txt", "b.txt")

	if inside.Items[1].ParentID == nil || *inside.Items[1].ParentID != mid {
		t.Fatalf("parentId = %+v", inside.Items[1].ParentID)
	}

	f.client.GetJSON("/api/files?account=h-alpha&folder=missing").AssertNotFound()
	f.client.GetJSON("/api/files?account=nope").AssertNotFound()
}

func TestFilesTrashFavoritesRecent(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")
	beta := f.add(t, "beta@example.com", "h-beta", "Beta")

	folder := alpha.AddFolder("", "Arsip")
	old := alpha.AddFile(folder, "lama.txt", nil, 10)
	mid := alpha.AddFile("", "tengah.txt", nil, 20)
	beta.AddFile("", "baru.txt", nil, 30)
	gone := beta.AddFile("", "terhapus.txt", nil, 40)
	alpha.SetFavorite0(mid, true)
	alpha.SetFavorite0(folder, true)
	beta.SetFavorite0(gone, true)

	f.client.DeleteJSON("/api/files/h-beta/" + gone).AssertOK()

	expectNames(t, "trash", list(t, f, "view=trash").Items, "terhapus.txt")
	expectNames(t, "trash account", list(t, f, "view=trash&account=h-alpha").Items)
	expectNames(t, "favorites", list(t, f, "view=favorites").Items, "Arsip", "tengah.txt")
	expectNames(t, "favorites account", list(t, f, "view=favorites&account=h-beta").Items)
	expectNames(t, "recent", list(t, f, "view=recent").Items, "baru.txt", "tengah.txt", "lama.txt")
	expectNames(t, "recent account", list(t, f, "view=recent&account=h-alpha").Items, "tengah.txt", "lama.txt")

	_ = old

	trash := list(t, f, "view=trash")
	if trash.Items[0].ParentID != nil || len(trash.Path) != 1 {
		t.Fatalf("trash = %+v", trash)
	}
}

func TestFilesRecentLimit(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")

	for index := 1; index <= 60; index++ {
		alpha.AddFile("", "berkas.txt", nil, int64(1000+index))
	}

	items := list(t, f, "view=recent").Items

	if len(items) != 50 || *items[0].Timestamp != 1060 || *items[49].Timestamp != 1011 {
		t.Fatalf("recent = %d first=%v last=%v", len(items), *items[0].Timestamp, *items[49].Timestamp)
	}
}

func TestFilesSearch(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")
	beta := f.add(t, "beta@example.com", "h-beta", "Beta")

	folder := alpha.AddFolder("", "Laporan 2026")
	alpha.AddFile(folder, "RINGKASAN laporan.pdf", nil, 1)
	alpha.AddFile("", "foto.jpg", nil, 2)
	trashed := beta.AddFile("", "laporan lama.txt", nil, 3)
	beta.AddFile("", "Laporan akhir.txt", nil, 4)

	f.client.DeleteJSON("/api/files/h-beta/" + trashed).AssertOK()

	result := f.client.GetJSON("/api/files/search?q=" + url.QueryEscape("LAPORAN")).AssertOK().JSON[listJSON]()
	expectNames(t, "search", result.Items, "Laporan 2026", "Laporan akhir.txt", "RINGKASAN laporan.pdf")

	f.client.GetJSON("/api/files/search?q=").AssertOK().AssertExactJSON(map[string]any{"items": []any{}})
	f.client.GetJSON("/api/files/search?q=tidakada").AssertOK().AssertExactJSON(map[string]any{"items": []any{}})

	for index := 0; index < 250; index++ {
		alpha.AddFile("", "massal.bin", nil, int64(index))
	}

	f.client.GetJSON("/api/files/search?q=massal").AssertOK().AssertJSONCount("items", 200)
}

func TestFilesMakeFolderRenameFavorite(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")

	made := f.client.PostJSON("/api/files/folder", map[string]any{"accountId": "h-alpha", "parentId": nil, "name": "  Baru  "}).AssertOK().
		JSON[struct {
		Item itemJSON `json:"item"`
	}]().Item

	if made.Name != "Baru" || !made.Directory || made.ParentID != nil || made.AccountLabel != "Alpha" || made.Kind != "folder" {
		t.Fatalf("made = %+v", made)
	}

	child := f.client.PostJSON("/api/files/folder", map[string]any{"accountId": "h-alpha", "parentId": made.ID, "name": "Anak"}).AssertOK().
		JSON[struct {
		Item itemJSON `json:"item"`
	}]().Item

	if child.ParentID == nil || *child.ParentID != made.ID {
		t.Fatalf("child = %+v", child)
	}

	f.client.PostJSON("/api/files/folder", map[string]any{"accountId": "h-alpha", "parentId": "hilang", "name": "X"}).AssertNotFound()
	f.client.PostJSON("/api/files/folder", map[string]any{"accountId": "nope", "parentId": nil, "name": "X"}).AssertNotFound()

	file := alpha.AddFile("", "lama.txt", nil, 5)

	renamed := f.client.PatchJSON("/api/files/h-alpha/"+file, map[string]any{"name": "baru.txt"}).AssertOK().
		JSON[struct {
		Item itemJSON `json:"item"`
	}]().Item

	if renamed.Name != "baru.txt" || renamed.ID != file {
		t.Fatalf("renamed = %+v", renamed)
	}

	both := f.client.PatchJSON("/api/files/h-alpha/"+file, map[string]any{"name": "akhir.txt", "favorite": true}).AssertOK().
		JSON[struct {
		Item itemJSON `json:"item"`
	}]().Item

	if both.Name != "akhir.txt" || !both.Favorite {
		t.Fatalf("both = %+v", both)
	}

	unfav := f.client.PatchJSON("/api/files/h-alpha/"+file, map[string]any{"favorite": false}).AssertOK().
		JSON[struct {
		Item itemJSON `json:"item"`
	}]().Item

	if unfav.Favorite || unfav.Name != "akhir.txt" {
		t.Fatalf("unfav = %+v", unfav)
	}

	f.client.PatchJSON("/api/files/h-alpha/hilang", map[string]any{"favorite": true}).AssertNotFound()
	f.client.PatchJSON("/api/files/h-alpha/"+file, map[string]any{"favorite": true}).AssertOK()
	expectNames(t, "favorites", list(t, f, "view=favorites").Items, "akhir.txt")
}

func TestFilesValidation(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")
	file := alpha.AddFile("", "a.txt", nil, 1)

	f.client.PostJSON("/api/files/folder", map[string]any{"accountId": "h-alpha", "parentId": nil, "name": "   "}).AssertUnprocessable().
		AssertJSON(map[string]string{"message": "Nama tidak boleh kosong"})
	f.client.PostJSON("/api/files/folder", map[string]any{"accountId": "h-alpha", "parentId": nil, "name": "a/b"}).AssertUnprocessable().
		AssertJSON(map[string]string{"message": "Nama tidak boleh mengandung tanda /"})
	f.client.PostJSON("/api/files/folder", map[string]any{"accountId": "", "parentId": nil, "name": "ok"}).AssertUnprocessable()
	f.client.PatchJSON("/api/files/h-alpha/"+file, map[string]any{"name": ""}).AssertUnprocessable().
		AssertJSON(map[string]string{"message": "Nama tidak boleh kosong"})
	f.client.PatchJSON("/api/files/h-alpha/"+file, map[string]any{"name": "x/y"}).AssertUnprocessable()
	f.client.PatchJSON("/api/files/h-alpha/"+file, map[string]any{}).AssertUnprocessable()
	f.client.PatchBody("/api/files/h-alpha/"+file, "application/json", []byte("{bukan json")).AssertBadRequest()

	expectNames(t, "unchanged", list(t, f, "view=browse").Items, "a.txt")
}

func TestFilesTrashRestoreDestroy(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")

	folder := alpha.AddFolder("", "Dokumen")
	file := alpha.AddFile(folder, "surat.txt", make([]byte, 400), 7)

	f.client.GetJSON("/api/accounts").AssertOK().AssertJSONPath("accounts.0.spaceUsed", 400)

	f.client.DeleteJSON("/api/files/h-alpha/" + file).AssertOK().AssertJSON(map[string]bool{"ok": true})
	expectNames(t, "folder after trash", list(t, f, "view=browse&account=h-alpha&folder="+folder).Items)
	expectNames(t, "trash", list(t, f, "view=trash").Items, "surat.txt")

	f.client.PostJSON("/api/files/h-alpha/"+file+"/restore", map[string]any{}).AssertOK().AssertJSON(map[string]bool{"ok": true})
	expectNames(t, "restored", list(t, f, "view=browse&account=h-alpha&folder="+folder).Items, "surat.txt")
	expectNames(t, "trash empty", list(t, f, "view=trash").Items)

	f.client.PostJSON("/api/files/h-alpha/"+file+"/restore", map[string]any{}).AssertUnprocessable()

	f.client.DeleteJSON("/api/files/h-alpha/" + file).AssertOK()
	f.client.DeleteJSON("/api/files/h-alpha/" + file + "?permanent=1").AssertOK()

	if alpha.Has(file) {
		t.Fatal("file still exists after permanent delete")
	}

	f.client.GetJSON("/api/accounts").AssertOK().AssertJSONPath("accounts.0.spaceUsed", 0)
	f.client.DeleteJSON("/api/files/h-alpha/" + file + "?permanent=1").AssertNotFound()
	f.client.DeleteJSON("/api/files/h-nope/" + file).AssertNotFound()
	f.client.DeleteJSON("/api/files/h-alpha/" + alpha.RootHandle()).AssertNotFound()
}

func TestFilesShareUnshare(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")
	file := alpha.AddFile("", "publik.txt", nil, 9)

	first := f.client.PostJSON("/api/files/h-alpha/"+file+"/share", map[string]any{}).AssertOK().JSON[map[string]string]()["url"]
	second := f.client.PostJSON("/api/files/h-alpha/"+file+"/share", map[string]any{}).AssertOK().JSON[map[string]string]()["url"]

	if first == "" || first != second {
		t.Fatalf("share urls = %q %q", first, second)
	}

	if !list(t, f, "view=browse").Items[0].Shared {
		t.Fatal("item not marked shared")
	}

	f.client.DeleteJSON("/api/files/h-alpha/" + file + "/share").AssertOK().AssertJSON(map[string]bool{"ok": true})

	if list(t, f, "view=browse").Items[0].Shared {
		t.Fatal("item still marked shared")
	}

	f.client.PostJSON("/api/files/h-alpha/hilang/share", map[string]any{}).AssertNotFound()
}

func TestFilesEmptyTrash(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")
	beta := f.add(t, "beta@example.com", "h-beta", "Beta")

	one := alpha.AddFile("", "satu.txt", make([]byte, 10), 1)
	two := beta.AddFile("", "dua.txt", make([]byte, 20), 2)
	three := beta.AddFile("", "tiga.txt", make([]byte, 30), 3)
	keep := alpha.AddFile("", "simpan.txt", nil, 4)

	f.client.DeleteJSON("/api/files/h-alpha/" + one).AssertOK()
	f.client.DeleteJSON("/api/files/h-beta/" + two).AssertOK()
	f.client.DeleteJSON("/api/files/h-beta/" + three).AssertOK()

	f.client.PostJSON("/api/trash/empty", map[string]string{"accountId": "h-beta"}).AssertOK().AssertJSON(map[string]bool{"ok": true})

	if beta.Has(two) || beta.Has(three) || !alpha.Has(one) {
		t.Fatal("per-account empty removed the wrong nodes")
	}

	f.client.PostJSON("/api/trash/empty", map[string]string{}).AssertOK()

	if alpha.Has(one) || !alpha.Has(keep) {
		t.Fatal("global empty removed the wrong nodes")
	}

	expectNames(t, "trash", list(t, f, "view=trash").Items)
	f.client.PostJSON("/api/trash/empty", map[string]string{"accountId": "nope"}).AssertNotFound()
	f.client.PostJSON("/api/trash/empty", map[string]string{}).AssertOK()
}

func TestFilesExpiredAccountMarkedAndSkipped(t *testing.T) {
	f := signedInWithDialer(t)

	alpha := f.add(t, "alpha@example.com", "h-alpha", "Alpha")
	beta := f.add(t, "beta@example.com", "h-beta", "Beta")

	alpha.AddFile("", "a.txt", nil, 1)
	beta.AddFile("", "b.txt", nil, 2)
	alpha.FailWith(testsupport.ErrExpiredSession)

	expectNames(t, "browse", list(t, f, "view=browse").Items, "b.txt")
	expectNames(t, "recent", list(t, f, "view=recent").Items, "b.txt")

	f.client.GetJSON("/api/accounts").AssertOK().
		AssertJSONPath("accounts.0.status", "error").
		AssertJSONPath("accounts.0.message", "Sesi MEGA kedaluwarsa, login ulang akun ini")

	res := f.client.GetJSON("/api/files?account=h-alpha").AssertStatus(409)
	res.AssertJSON(map[string]string{"message": "Sesi MEGA kedaluwarsa, login ulang akun ini"})

	f.client.PostJSON("/api/files/folder", map[string]any{"accountId": "h-alpha", "parentId": nil, "name": "X"}).AssertStatus(409)
}
