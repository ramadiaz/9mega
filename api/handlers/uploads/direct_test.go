package uploads_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"net/http"
	"testing"
)

type initResponse struct {
	SessionID    string `json:"sessionId"`
	AccountID    string `json:"accountId"`
	AccountLabel string `json:"accountLabel"`
	UploadURL    string `json:"uploadUrl"`
	JobID        string `json:"jobId"`
}

type directResponse struct {
	URL        string `json:"url"`
	Size       int64  `json:"size"`
	Name       string `json:"name"`
	Key        string `json:"key"`
	Mime       string `json:"mime"`
	InlineSafe bool   `json:"inlineSafe"`
}

type planResponse struct {
	Entries []struct {
		Path      string `json:"path"`
		AccountID string `json:"accountId"`
		NodeID    string `json:"nodeId"`
		Size      int64  `json:"size"`
		URL       string `json:"url"`
		Key       string `json:"key"`
	} `json:"entries"`
	TotalBytes int64 `json:"totalBytes"`
}

func encode(raw []byte) string {
	return base64.RawURLEncoding.EncodeToString(raw)
}

func completeBodyOf(completion string) map[string]string {
	return map[string]string{
		"completion": completion,
		"key":        encode(bytes.Repeat([]byte{1}, 16)),
		"nonce":      encode(bytes.Repeat([]byte{2}, 8)),
		"mac":        encode(bytes.Repeat([]byte{3}, 8)),
	}
}

func TestDirectUploadFlow(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	f.add(t, "h-beta", "Beta")

	setFree(alpha, 5<<30)

	init := f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "h-alpha", "folder": "root", "name": "foto.jpg", "size": 1234}).AssertOK().JSON[initResponse]()

	if init.SessionID == "" || init.AccountID != "h-alpha" || init.AccountLabel != "Alpha" || init.UploadURL == "" || init.JobID != init.SessionID {
		t.Fatalf("init = %+v", init)
	}

	jobs := f.jobs(t)
	if len(jobs) != 1 || jobs[0].Operation != "upload" || jobs[0].Status != "running" || jobs[0].BytesTotal != 1234 {
		t.Fatalf("jobs = %+v", jobs)
	}

	f.client.PatchJSON("/api/upload/direct/"+init.SessionID, map[string]int64{"bytesDone": 600}).AssertOK()

	if f.jobs(t)[0].BytesDone != 600 {
		t.Fatalf("bytesDone = %d", f.jobs(t)[0].BytesDone)
	}

	res := f.client.PostJSON("/api/upload/direct/"+init.SessionID+"/complete", completeBodyOf("token-selesai")).AssertOK().JSON[itemResponse]()
	if res.Item.Name != "foto.jpg" || res.Item.AccountID != "h-alpha" || res.Item.ParentID != nil {
		t.Fatalf("item = %+v", res.Item)
	}

	final := f.jobs(t)[0]
	if final.Status != "done" || final.BytesDone != 1234 || final.ItemsDone != 1 {
		t.Fatalf("final job = %+v", final)
	}

	f.client.PostJSON("/api/upload/direct/"+init.SessionID+"/complete", completeBodyOf("token-selesai")).AssertNotFound()
}

func TestDirectUploadAutoPicksAccountAndRejectsWhenFull(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	beta := f.add(t, "h-beta", "Beta")

	setFree(alpha, 10)
	setFree(beta, 1<<30)

	init := f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "auto", "name": "besar.bin", "size": 5000}).AssertOK().JSON[initResponse]()
	if init.AccountID != "h-beta" {
		t.Fatalf("account = %s", init.AccountID)
	}

	setFree(beta, 10)

	f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "auto", "name": "x.bin", "size": 1 << 30}).AssertStatus(http.StatusInsufficientStorage)
}

func TestDirectUploadValidationAndCancel(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")

	setFree(alpha, 1<<30)

	f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "h-alpha", "name": "a/b.txt", "size": 1}).AssertUnprocessable()
	f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "h-alpha", "name": "", "size": 1}).AssertUnprocessable()
	f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "h-alpha", "name": "a.txt", "size": -1}).AssertUnprocessable()
	f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "", "name": "a.txt", "size": 1}).AssertUnprocessable()
	f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "h-alpha", "folder": "tidak-ada", "name": "a.txt", "size": 1}).AssertNotFound()

	init := f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "h-alpha", "name": "a.txt", "size": 10}).AssertOK().JSON[initResponse]()

	bad := completeBodyOf("tok")
	bad["key"] = encode([]byte{1, 2, 3})
	f.client.PostJSON("/api/upload/direct/"+init.SessionID+"/complete", bad).AssertUnprocessable()

	second := f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "h-alpha", "name": "b.txt", "size": 10}).AssertOK().JSON[initResponse]()

	f.client.Delete("/api/upload/direct/" + second.SessionID).AssertOK()

	for _, job := range f.jobs(t) {
		if job.ID == second.SessionID && job.Status != "cancelled" {
			t.Fatalf("job = %+v", job)
		}
	}

	f.client.PostJSON("/api/upload/direct/nope/complete", completeBodyOf("tok")).AssertNotFound()
	f.client.PatchJSON("/api/upload/direct/nope", map[string]int64{"bytesDone": 1}).AssertNotFound()
}

func TestDirectUploadReservesQuotaUntilFinished(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")

	setFree(alpha, 1000)

	first := f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "h-alpha", "name": "a.bin", "size": 800}).AssertOK().JSON[initResponse]()

	f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "h-alpha", "name": "b.bin", "size": 800}).AssertStatus(http.StatusInsufficientStorage)

	f.client.Delete("/api/upload/direct/" + first.SessionID).AssertOK()

	f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "h-alpha", "name": "b.bin", "size": 800}).AssertOK()
}

func TestDirectUploadRequiresLogin(t *testing.T) {
	f := newFleet(t)

	f.client.PostJSON("/api/auth/logout", map[string]string{}).AssertOK()

	f.client.PostJSON("/api/upload/direct/init", map[string]any{"account": "auto", "name": "a.txt", "size": 1}).AssertUnauthorized()
	f.client.Get("/api/files/h-alpha/xx/direct").AssertUnauthorized()
	f.client.PostJSON("/api/files/zip/plan", map[string]any{"items": []any{}}).AssertUnauthorized()
}

func TestDirectDownloadInfo(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")

	data := sample(5000)
	file := alpha.AddFile(alpha.RootHandle(), "catatan.txt", data, 100)
	folder := alpha.AddFolder(alpha.RootHandle(), "map")
	svg := alpha.AddFile(alpha.RootHandle(), "gambar.svg", []byte("<svg/>"), 100)

	res := f.client.Get("/api/files/h-alpha/" + file + "/direct").AssertOK().JSON[directResponse]()
	if res.Name != "catatan.txt" || res.Size != 5000 || res.URL == "" || !res.InlineSafe || res.Mime == "" {
		t.Fatalf("response = %+v", res)
	}

	key, err := base64.RawURLEncoding.DecodeString(res.Key)
	if err != nil || len(key) != 32 {
		t.Fatalf("key = %v err = %v", key, err)
	}

	if f.client.Get("/api/files/h-alpha/" + svg + "/direct").AssertOK().JSON[directResponse]().InlineSafe {
		t.Fatal("svg must not be inline safe")
	}

	f.client.Get("/api/files/h-alpha/" + folder + "/direct").AssertStatus(http.StatusBadRequest)
	f.client.Get("/api/files/h-alpha/nope/direct").AssertNotFound()
	f.client.Get("/api/files/h-none/" + file + "/direct").AssertNotFound()
}

func TestZipPlan(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	beta := f.add(t, "h-beta", "Beta")

	folder := alpha.AddFolder(alpha.RootHandle(), "Dokumen")
	alpha.AddFile(folder, "a.txt", sample(100), 1)
	alpha.AddFile(folder, "kosong.txt", nil, 1)
	nested := alpha.AddFolder(folder, "Dalam")
	alpha.AddFile(nested, "b.bin", sample(300), 1)
	other := beta.AddFile(beta.RootHandle(), "Dokumen", sample(50), 1)

	res := f.client.PostJSON("/api/files/zip/plan", map[string]any{"items": []map[string]string{
		{"accountId": "h-alpha", "nodeId": folder},
		{"accountId": "h-beta", "nodeId": other},
	}}).AssertOK().JSON[planResponse]()

	paths := map[string]int64{}

	for _, entry := range res.Entries {
		paths[entry.Path] = entry.Size

		if entry.Size > 0 && (entry.URL == "" || entry.Key == "" || entry.AccountID == "" || entry.NodeID == "") {
			t.Fatalf("entry = %+v", entry)
		}

		if entry.Size == 0 && entry.URL != "" {
			t.Fatalf("empty file must not request a ticket: %+v", entry)
		}
	}

	want := map[string]int64{"Dokumen/a.txt": 100, "Dokumen/kosong.txt": 0, "Dokumen/Dalam/b.bin": 300, "Dokumen (2)": 50}
	if len(paths) != len(want) {
		t.Fatalf("paths = %v", paths)
	}

	for path, size := range want {
		if got, ok := paths[path]; !ok || got != size {
			t.Fatalf("paths = %v, want %v", paths, want)
		}
	}

	if res.TotalBytes != 450 {
		t.Fatalf("total = %d", res.TotalBytes)
	}

	f.client.PostJSON("/api/files/zip/plan", map[string]any{"items": []any{}}).AssertUnprocessable()
	f.client.PostJSON("/api/files/zip/plan", map[string]any{"items": []map[string]string{{"accountId": "h-alpha", "nodeId": "nope"}}}).AssertNotFound()
}

func TestZipPlanMatchesProxyArchive(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")

	folder := alpha.AddFolder(alpha.RootHandle(), "Set")
	alpha.AddFile(folder, "x.txt", sample(10), 1)

	items := map[string]any{"items": []map[string]string{{"accountId": "h-alpha", "nodeId": folder}}}

	plan := f.client.PostJSON("/api/files/zip/plan", items).AssertOK().JSON[planResponse]()
	archive := f.client.PostJSON("/api/files/zip", items).AssertOK()

	reader, err := zip.NewReader(bytes.NewReader([]byte(archive.Body)), int64(len(archive.Body)))
	if err != nil {
		t.Fatal(err)
	}

	files := 0

	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}

		files++

		found := false

		for _, entry := range plan.Entries {
			found = found || entry.Path == file.Name
		}

		if !found {
			t.Fatalf("%s missing from plan", file.Name)
		}
	}

	if files != len(plan.Entries) {
		t.Fatalf("files = %d plan = %d", files, len(plan.Entries))
	}
}
