package uploads_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"app/mega"
	"app/services"
	"app/testsupport"
	"app/transfer"
)

type itemResponse struct {
	Item struct {
		ID           string  `json:"id"`
		AccountID    string  `json:"accountId"`
		AccountLabel string  `json:"accountLabel"`
		Name         string  `json:"name"`
		Size         *int64  `json:"size"`
		ParentID     *string `json:"parentId"`
		Kind         string  `json:"kind"`
	} `json:"item"`
}

func uploadPath(account, folder, name string, size int) string {
	query := url.Values{"account": {account}, "name": {name}}
	if folder != "" {
		query.Set("folder", folder)
	}

	if size >= 0 {
		query.Set("size", strconv.Itoa(size))
	}

	return "/api/upload?" + query.Encode()
}

func setFree(client interface{ SetQuota(mega.Quota) }, free uint64) {
	client.SetQuota(mega.Quota{Plan: "Free", SpaceUsed: 100 << 20, SpaceTotal: 100<<20 + free})
}

func TestUploadToSpecificAccount(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	f.add(t, "h-beta", "Beta")

	data := sample(300_000)

	res := f.client.PostBody(uploadPath("h-alpha", "root", "hasil.bin", len(data)), "application/octet-stream", data).AssertOK()

	parsed := res.JSON[itemResponse]()
	if parsed.Item.Name != "hasil.bin" || parsed.Item.AccountID != "h-alpha" || parsed.Item.AccountLabel != "Alpha" || parsed.Item.Kind != "other" ||
		parsed.Item.Size == nil || *parsed.Item.Size != int64(len(data)) || parsed.Item.ParentID != nil {
		t.Fatalf("item = %+v", parsed.Item)
	}

	if !bytes.Equal(alpha.Content(parsed.Item.ID), data) {
		t.Fatal("stored bytes differ")
	}
}

func TestUploadIntoFolder(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	folder := alpha.AddFolder("", "Tujuan")

	res := f.client.PostBody(uploadPath("h-alpha", folder, "a.txt", 3), "text/plain", []byte("abc")).AssertOK()

	parsed := res.JSON[itemResponse]()
	if parsed.Item.ParentID == nil || *parsed.Item.ParentID != folder {
		t.Fatalf("parent = %v", parsed.Item.ParentID)
	}
}

func TestUploadEmptyFileAndSizeFromContentLength(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")

	res := f.client.PostBody(uploadPath("h-alpha", "root", "kosong.txt", 0), "application/octet-stream", nil).AssertOK()
	if size := res.JSON[itemResponse]().Item.Size; size == nil || *size != 0 {
		t.Fatalf("size = %v", size)
	}

	res = f.client.PostBody(uploadPath("h-alpha", "root", "tanpa-size.txt", -1), "application/octet-stream", []byte("12345")).AssertOK()

	parsed := res.JSON[itemResponse]()
	if string(alpha.Content(parsed.Item.ID)) != "12345" {
		t.Fatal("content-length based upload differs")
	}
}

func TestUploadBodyLargerThanFrameworkDefaults(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")

	data := sample(20 << 20)

	res := f.client.PostBody(uploadPath("h-alpha", "root", "besar.bin", len(data)), "application/octet-stream", data).AssertOK()

	if !bytes.Equal(alpha.Content(res.JSON[itemResponse]().Item.ID), data) {
		t.Fatal("large upload corrupted")
	}

	multipart := f.client.PostBody(uploadPath("h-alpha", "root", "form.bin", len(data)), "multipart/form-data; boundary=x", data)
	if multipart.Status == http.StatusRequestEntityTooLarge {
		t.Fatalf("multipart content type hit the upload limit: %d", multipart.Status)
	}

	json := f.client.PostBody(uploadPath("h-alpha", "root", "json.bin", len(data)), "application/json", data)
	if json.Status == http.StatusRequestEntityTooLarge {
		t.Fatalf("json content type hit the body limit: %d", json.Status)
	}
}

func TestUploadValidation(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	file := alpha.AddFile("", "berkas.txt", []byte("x"), 0)
	trashed := alpha.AddFolder(alpha.TrashHandle(), "Sampah")

	long := string(bytes.Repeat([]byte("a"), 256))

	cases := []struct {
		name    string
		path    string
		body    []byte
		status  int
		message string
	}{
		{"empty name", uploadPath("h-alpha", "root", "", 1), []byte("x"), 422, "Nama berkas tidak boleh kosong"},
		{"blank name", uploadPath("h-alpha", "root", "   ", 1), []byte("x"), 422, "Nama berkas tidak boleh kosong"},
		{"slash", uploadPath("h-alpha", "root", "a/b", 1), []byte("x"), 422, "Nama berkas tidak boleh mengandung tanda /"},
		{"control", uploadPath("h-alpha", "root", "a\nb", 1), []byte("x"), 422, "Nama berkas mengandung karakter yang tidak diizinkan"},
		{"too long", uploadPath("h-alpha", "root", long, 1), []byte("x"), 422, "Nama berkas terlalu panjang (maksimal 255 karakter)"},
		{"missing account", "/api/upload?name=a&size=1", []byte("x"), 422, "Akun tujuan wajib diisi"},
		{"unknown account", uploadPath("tidak-ada", "root", "a", 1), []byte("x"), 404, "Akun tidak ditemukan"},
		{"unknown folder", uploadPath("h-alpha", "tidak-ada", "a", 1), []byte("x"), 404, "Folder tujuan tidak ditemukan"},
		{"file as folder", uploadPath("h-alpha", file, "a", 1), []byte("x"), 404, "Folder tujuan tidak ditemukan"},
		{"trashed folder", uploadPath("h-alpha", trashed, "a", 1), []byte("x"), 404, "Folder tujuan tidak ditemukan"},
		{"trash itself", uploadPath("h-alpha", alpha.TrashHandle(), "a", 1), []byte("x"), 404, "Folder tujuan tidak ditemukan"},
		{"bad size", "/api/upload?account=h-alpha&name=a&size=abc", []byte("x"), 422, "Ukuran berkas tidak valid"},
		{"negative size", "/api/upload?account=h-alpha&name=a&size=-5", []byte("x"), 422, "Ukuran berkas tidak valid"},
		{"size mismatch header", uploadPath("h-alpha", "root", "a", 9), []byte("x"), 422, "Ukuran berkas tidak sesuai dengan isi yang dikirim"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := f.client.PostBody(c.path, "application/octet-stream", c.body)
			if res.Status != c.status {
				t.Fatalf("status = %d, want %d: %s", res.Status, c.status, res.Body)
			}

			res.AssertJSON(map[string]string{"message": c.message})
		})
	}

	if alpha.uploadCalls.Load() != 0 {
		t.Fatal("invalid requests reached MEGA")
	}
}

func TestUploadWithoutKnownSizeIsRejected(t *testing.T) {
	f := newFleet(t)
	f.add(t, "h-alpha", "Alpha")

	request := httptest.NewRequest(http.MethodPost, uploadPath("h-alpha", "root", "a.txt", -1), nil)
	request.ContentLength = -1
	request.Body = http.NoBody

	res := f.client.Do(request)
	if res.Status != http.StatusLengthRequired {
		t.Fatalf("status = %d: %s", res.Status, res.Body)
	}
}

func TestUploadBodyLengthMustMatchDeclaredSize(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")

	request := httptest.NewRequest(http.MethodPost, uploadPath("h-alpha", "root", "a.txt", 10), bytes.NewReader([]byte("12345")))
	request.ContentLength = -1

	res := f.client.Do(request)
	if res.Status != 400 {
		t.Fatalf("short body status = %d: %s", res.Status, res.Body)
	}

	res.AssertJSON(map[string]string{"message": "Isi unggahan lebih pendek dari ukuran yang dinyatakan"})

	request = httptest.NewRequest(http.MethodPost, uploadPath("h-alpha", "root", "b.txt", 3), bytes.NewReader([]byte("123456")))
	request.ContentLength = -1

	res = f.client.Do(request)
	if res.Status != 400 {
		t.Fatalf("long body status = %d: %s", res.Status, res.Body)
	}

	if alpha.uploadCalls.Load() != 2 {
		t.Fatalf("uploads = %d", alpha.uploadCalls.Load())
	}

	for _, job := range f.jobs(t) {
		if job.Status != transfer.StatusError {
			t.Errorf("job %s status = %s", job.Title, job.Status)
		}
	}
}

func TestUploadInsufficientQuotaDoesNotReadBody(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	setFree(alpha, 1000)

	reader := &countingBody{data: bytes.Repeat([]byte("x"), 2000)}

	request := httptest.NewRequest(http.MethodPost, uploadPath("h-alpha", "root", "a.bin", 2000), reader)
	request.ContentLength = 2000

	res := f.client.Do(request)
	if res.Status != http.StatusInsufficientStorage {
		t.Fatalf("status = %d: %s", res.Status, res.Body)
	}

	res.AssertJSON(map[string]string{"message": "Ruang penyimpanan akun Alpha tidak cukup untuk berkas ini"})

	if reader.read != 0 {
		t.Fatalf("read %d body bytes before rejecting", reader.read)
	}

	if alpha.uploadCalls.Load() != 0 {
		t.Fatal("reached MEGA")
	}

	if len(f.jobs(t)) != 0 {
		t.Fatalf("jobs = %+v", f.jobs(t))
	}

	f.client.PostBody(uploadPath("h-alpha", "root", "ok.bin", 1000), "application/octet-stream", bytes.Repeat([]byte("x"), 1000)).AssertOK()
}

type countingBody struct {
	data []byte
	read int
}

func (c *countingBody) Read(p []byte) (int, error) {
	if c.read >= len(c.data) {
		return 0, fmt.Errorf("eof")
	}

	n := copy(p, c.data[c.read:])
	c.read += n

	return n, nil
}

func (c *countingBody) Close() error { return nil }

func TestUploadReserveBytesCountsAgainstQuota(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	setFree(alpha, 1000)

	f.client.PutJSON("/api/settings", map[string]any{"routingStrategy": "most-free", "reserveBytes": 600, "excludedAccountIds": []string{}}).AssertOK()

	f.client.PostBody(uploadPath("h-alpha", "root", "a", 500), "application/octet-stream", bytes.Repeat([]byte("x"), 500)).AssertStatus(http.StatusInsufficientStorage)
	f.client.PostBody(uploadPath("h-alpha", "root", "a", 400), "application/octet-stream", bytes.Repeat([]byte("x"), 400)).AssertOK()
}

func TestUploadAutoStrategies(t *testing.T) {
	cases := []struct {
		strategy string
		reserve  int64
		excluded []string
		sizes    []int
		want     []string
	}{
		{"most-free", 0, nil, []int{10, 10}, []string{"h-beta", "h-beta"}},
		{"fill-first", 0, nil, []int{10, 10}, []string{"h-alpha", "h-alpha"}},
		{"round-robin", 0, nil, []int{10, 10, 10, 10}, []string{"h-alpha", "h-beta", "h-gamma", "h-alpha"}},
		{"most-free", 0, []string{"h-beta"}, []int{10}, []string{"h-gamma"}},
		{"fill-first", 0, []string{"h-alpha"}, []int{10}, []string{"h-beta"}},
		{"fill-first", 5000, nil, []int{10}, []string{"h-beta"}},
		{"round-robin", 0, []string{"h-beta"}, []int{10, 10, 10}, []string{"h-alpha", "h-gamma", "h-alpha"}},
	}

	for _, c := range cases {
		t.Run(fmt.Sprintf("%s reserve=%d excluded=%v", c.strategy, c.reserve, c.excluded), func(t *testing.T) {
			f := newFleet(t)
			alpha := f.add(t, "h-alpha", "Alpha")
			beta := f.add(t, "h-beta", "Beta")
			gamma := f.add(t, "h-gamma", "Gamma")

			setFree(alpha, 4000)
			setFree(beta, 90000)
			setFree(gamma, 50000)

			excluded := c.excluded
			if excluded == nil {
				excluded = []string{}
			}

			f.client.PutJSON("/api/settings", map[string]any{"routingStrategy": c.strategy, "reserveBytes": c.reserve, "excludedAccountIds": excluded}).AssertOK()

			for index, size := range c.sizes {
				name := fmt.Sprintf("auto-%d.bin", index)
				res := f.client.PostBody(uploadPath("auto", "folder-diabaikan", name, size), "application/octet-stream", bytes.Repeat([]byte("z"), size)).AssertOK()

				parsed := res.JSON[itemResponse]()
				if parsed.Item.AccountID != c.want[index] {
					t.Fatalf("upload %d went to %s, want %s", index, parsed.Item.AccountID, c.want[index])
				}

				if parsed.Item.ParentID != nil {
					t.Fatalf("auto upload ignored root: parent %v", *parsed.Item.ParentID)
				}
			}
		})
	}
}

func TestUploadAutoNothingFits(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	beta := f.add(t, "h-beta", "Beta")

	setFree(alpha, 100)
	setFree(beta, 200)

	res := f.client.PostBody(uploadPath("auto", "", "besar.bin", 500), "application/octet-stream", bytes.Repeat([]byte("x"), 500))
	if res.Status != http.StatusInsufficientStorage {
		t.Fatalf("status = %d: %s", res.Status, res.Body)
	}

	res.AssertJSON(map[string]string{"message": "Tidak ada akun dengan ruang kosong yang cukup untuk berkas ini"})
}

func TestUploadAutoWithoutAccounts(t *testing.T) {
	f := newFleet(t)

	f.client.PostBody(uploadPath("auto", "", "a", 1), "application/octet-stream", []byte("x")).AssertStatus(http.StatusConflict).
		AssertJSON(map[string]string{"message": "Belum ada akun MEGA yang siap dipakai"})
}

func TestUploadAutoSkipsBrokenAccounts(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	beta := f.add(t, "h-beta", "Beta")

	setFree(alpha, 90000)
	setFree(beta, 1000)
	alpha.FailWith(testsupport.ErrExpiredSession)

	res := f.client.PostBody(uploadPath("auto", "", "a", 10), "application/octet-stream", bytes.Repeat([]byte("x"), 10)).AssertOK()
	if got := res.JSON[itemResponse]().Item.AccountID; got != "h-beta" {
		t.Fatalf("went to %s", got)
	}
}

func TestUploadAutoConcurrentRoundRobinIsSafe(t *testing.T) {
	f := newFleet(t)
	accounts := []*account{f.add(t, "h-a", "A"), f.add(t, "h-b", "B"), f.add(t, "h-c", "C")}

	for _, a := range accounts {
		setFree(a, 1<<30)
	}

	f.client.PutJSON("/api/settings", map[string]any{"routingStrategy": "round-robin", "reserveBytes": 0, "excludedAccountIds": []string{}}).AssertOK()

	const total = 12

	results := make(chan string, total)

	for index := range total {
		go func() {
			res := f.client.PostBody(uploadPath("auto", "", fmt.Sprintf("c-%d", index), 4), "application/octet-stream", []byte("data"))
			if res.Status != 200 {
				results <- "gagal:" + res.Body

				return
			}

			results <- res.JSON[itemResponse]().Item.AccountID
		}()
	}

	counts := map[string]int{}

	for range total {
		counts[<-results]++
	}

	for _, a := range []string{"h-a", "h-b", "h-c"} {
		if counts[a] != total/3 {
			t.Fatalf("distribution = %v", counts)
		}
	}
}

func TestUploadCreatesJobAndProgress(t *testing.T) {
	f := newFleet(t)
	f.add(t, "h-alpha", "Utama")

	data := sample(500_000)

	f.client.PostBody(uploadPath("h-alpha", "root", "laporan.pdf", len(data)), "application/pdf", data).AssertOK()

	jobs := f.jobs(t)
	if len(jobs) != 1 {
		t.Fatalf("jobs = %+v", jobs)
	}

	job := jobs[0]
	if job.Operation != "upload" || job.Title != "laporan.pdf" || job.Status != transfer.StatusDone || job.BytesDone != int64(len(data)) || job.BytesTotal != int64(len(data)) ||
		job.ItemsDone != 1 || job.ItemsTotal != 1 || job.SourceAccountLabel != nil || job.TargetAccountLabel == nil || *job.TargetAccountLabel != "Utama" || job.FinishedAt == nil {
		t.Fatalf("job = %+v", job)
	}

	f.client.GetJSON("/api/jobs").AssertOK().AssertJSONPath("jobs.0.operation", "upload").AssertJSONPath("jobs.0.status", "done")
}

func TestUploadMegaFailuresAreReportedAndMapped(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")

	alpha.failUpload = mega.EOVERQUOTA

	res := f.client.PostBody(uploadPath("h-alpha", "root", "a", 1), "application/octet-stream", []byte("x"))
	if res.Status != http.StatusInsufficientStorage {
		t.Fatalf("status = %d: %s", res.Status, res.Body)
	}

	alpha.failUpload = mega.EEXIST
	f.client.PostBody(uploadPath("h-alpha", "root", "a", 1), "application/octet-stream", []byte("x")).AssertStatus(http.StatusConflict)

	alpha.failUpload = fmt.Errorf("sambungan putus")
	f.client.PostBody(uploadPath("h-alpha", "root", "a", 1), "application/octet-stream", []byte("x")).AssertStatus(http.StatusBadGateway).
		AssertJSON(map[string]string{"message": "Gagal menghubungi MEGA"})

	for _, job := range f.jobs(t) {
		if job.Status != transfer.StatusError || job.Message == nil {
			t.Errorf("job = %+v", job)
		}
	}

	alpha.failUpload = testsupport.ErrExpiredSession

	f.client.PostBody(uploadPath("h-alpha", "root", "a", 1), "application/octet-stream", []byte("x")).AssertStatus(http.StatusConflict).
		AssertJSON(map[string]string{"message": "Sesi MEGA kedaluwarsa, login ulang akun ini"})

	f.client.GetJSON("/api/accounts").AssertOK().AssertJSONPath("accounts.0.status", "error")
}

func TestUploadInvalidatesQuotaCache(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")

	f.client.GetJSON("/api/accounts").AssertOK()
	before := alpha.QuotaCalls.Load()

	f.client.PostBody(uploadPath("h-alpha", "root", "a", 4), "application/octet-stream", []byte("data")).AssertOK()
	afterUpload := alpha.QuotaCalls.Load()

	f.client.GetJSON("/api/accounts").AssertOK()

	if alpha.QuotaCalls.Load() <= afterUpload || afterUpload < before {
		t.Fatalf("quota calls before=%d upload=%d after=%d", before, afterUpload, alpha.QuotaCalls.Load())
	}
}

func TestUploadCancelledByJobCancel(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	alpha.started = make(chan struct{})
	alpha.gate = make(chan struct{})

	data := sample(1 << 20)

	done := make(chan int, 1)

	go func() {
		done <- f.client.PostBody(uploadPath("h-alpha", "root", "batal.bin", len(data)), "application/octet-stream", data).Status
	}()

	select {
	case <-alpha.started:
	case <-time.After(5 * time.Second):
		t.Fatal("upload never started")
	}

	manager := services.From(f.client.Context()).Transfers

	jobs := manager.List()
	if len(jobs) != 1 || jobs[0].Status != transfer.StatusRunning || jobs[0].Operation != "upload" {
		t.Fatalf("jobs = %+v", jobs)
	}

	if !manager.Cancel(jobs[0].ID) {
		t.Fatal("cancel refused")
	}

	select {
	case status := <-done:
		if status != http.StatusConflict {
			t.Fatalf("status = %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not stop after cancel")
	}

	jobs = manager.List()
	if jobs[0].Status != transfer.StatusCancelled {
		t.Fatalf("job = %+v", jobs[0])
	}

	for _, entry := range mustEntries(t, alpha) {
		if entry.Name == "batal.bin" {
			t.Fatal("cancelled upload was stored")
		}
	}
}

func mustEntries(t *testing.T, a *account) []mega.Entry {
	t.Helper()

	entries, err := a.Entries(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	return entries
}

func TestUploadCancelledByClientDisconnect(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	alpha.started = make(chan struct{})
	alpha.gate = make(chan struct{})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	data := sample(1 << 20)

	request := httptest.NewRequest(http.MethodPost, uploadPath("h-alpha", "root", "putus.bin", len(data)), bytes.NewReader(data)).WithContext(ctx)
	request.Header.Set("Content-Type", "application/octet-stream")

	finished := make(chan struct{})

	go func() {
		defer close(finished)

		f.client.Do(request)
	}()

	select {
	case <-alpha.started:
	case <-time.After(5 * time.Second):
		t.Fatal("upload never started")
	}

	cancel()

	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not stop after disconnect")
	}

	manager := services.From(f.client.Context()).Transfers

	deadline := time.Now().Add(2 * time.Second)

	for time.Now().Before(deadline) {
		if jobs := manager.List(); len(jobs) == 1 && jobs[0].Status != transfer.StatusRunning {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	jobs := manager.List()
	if len(jobs) != 1 || jobs[0].Status != transfer.StatusCancelled {
		t.Fatalf("jobs = %+v", jobs)
	}
}

func TestUploadRejectsCrossOrigin(t *testing.T) {
	f := newFleet(t)
	f.add(t, "h-alpha", "Alpha")

	f.client.WithHeader("Sec-Fetch-Site", "cross-site").PostBody(uploadPath("h-alpha", "root", "a", 1), "application/octet-stream", []byte("x")).AssertForbidden()
	f.client.WithHeader("Sec-Fetch-Site", "cross-site").PostJSON("/api/files/zip", map[string]any{"items": []any{}}).AssertForbidden()
}
