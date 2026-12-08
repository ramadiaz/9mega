package uploads_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func sample(size int) []byte {
	data := make([]byte, size)
	for index := range data {
		data[index] = byte(index*7 + index/251)
	}

	return data
}

func downloadURL(account, node string, query string) string {
	path := "/api/files/" + account + "/" + node + "/download"
	if query != "" {
		path += "?" + query
	}

	return path
}

func TestDownloadRequiresSession(t *testing.T) {
	f := newFleet(t)

	f.client.NewBrowser().Get(downloadURL("a", "b", "")).AssertUnauthorized()
	f.client.NewBrowser().PostJSON("/api/files/zip", map[string]any{"items": []any{}}).AssertUnauthorized()
	f.client.NewBrowser().PostBody("/api/upload?account=auto&name=a&size=1", "application/octet-stream", []byte("x")).AssertUnauthorized()
}

func TestDownloadFull(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	data := sample(100_000)
	node := alpha.AddFile("", "laporan.pdf", data, 0)

	res := f.client.Get(downloadURL("h-alpha", node, "")).AssertOK()

	if res.Body != string(data) {
		t.Fatal("body differs")
	}

	want := map[string]string{
		"Content-Length":         strconv.Itoa(len(data)),
		"Content-Type":           "application/pdf",
		"Accept-Ranges":          "bytes",
		"X-Content-Type-Options": "nosniff",
		"Content-Disposition":    `attachment; filename="laporan.pdf"; filename*=UTF-8''laporan.pdf`,
	}

	for key, value := range want {
		if got := res.Header.Get(key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
}

func TestDownloadRanges(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	data := sample(1000)
	node := alpha.AddFile("", "data.bin", data, 0)

	cases := []struct {
		header string
		status int
		body   []byte
		rng    string
	}{
		{"bytes=0-9", 206, data[0:10], "bytes 0-9/1000"},
		{"bytes=990-", 206, data[990:], "bytes 990-999/1000"},
		{"bytes=-25", 206, data[975:], "bytes 975-999/1000"},
		{"bytes=500-5000", 206, data[500:], "bytes 500-999/1000"},
		{"bytes=0-999", 206, data, "bytes 0-999/1000"},
		{"bytes=1000-", 416, nil, "bytes */1000"},
		{"bytes=20-10", 416, nil, "bytes */1000"},
		{"bytes=abc", 416, nil, "bytes */1000"},
		{"bytes=0-1,4-5", 200, data, ""},
	}

	for _, c := range cases {
		t.Run(c.header, func(t *testing.T) {
			res := f.client.WithHeader("Range", c.header).Get(downloadURL("h-alpha", node, ""))

			if res.Status != c.status {
				t.Fatalf("status = %d, want %d: %s", res.Status, c.status, res.Body)
			}

			if got := res.Header.Get("Content-Range"); got != c.rng {
				t.Errorf("Content-Range = %q, want %q", got, c.rng)
			}

			if c.status != 416 {
				if res.Body != string(c.body) {
					t.Errorf("body mismatch: %d bytes, want %d", len(res.Body), len(c.body))
				}

				if got := res.Header.Get("Content-Length"); got != strconv.Itoa(len(c.body)) {
					t.Errorf("Content-Length = %q, want %d", got, len(c.body))
				}
			}
		})
	}
}

func TestDownloadFolderAndMissing(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	folder := alpha.AddFolder("", "Dokumen")

	res := f.client.Get(downloadURL("h-alpha", folder, ""))
	if res.Status != 400 {
		t.Fatalf("status = %d: %s", res.Status, res.Body)
	}

	res.AssertJSON(map[string]string{"message": "Folder tidak bisa diunduh langsung, unduh sebagai ZIP"})

	f.client.Get(downloadURL("h-alpha", "tidak-ada", "")).AssertNotFound().AssertJSON(map[string]string{"message": "Berkas tidak ditemukan"})
	f.client.Get(downloadURL("tidak-ada", "x", "")).AssertNotFound()
}

func TestDownloadHead(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	data := sample(5000)
	node := alpha.AddFile("", "gambar.png", data, 0)

	res := f.client.Head(downloadURL("h-alpha", node, "")).AssertOK()

	if res.Body != "" {
		t.Fatalf("HEAD returned %d body bytes", len(res.Body))
	}

	if got := res.Header.Get("Content-Length"); got != "5000" {
		t.Fatalf("Content-Length = %q", got)
	}

	if alpha.opened.Load() != 0 {
		t.Fatal("HEAD opened the remote stream")
	}

	partial := f.client.WithHeader("Range", "bytes=10-19").Head(downloadURL("h-alpha", node, ""))
	if partial.Status != 206 || partial.Header.Get("Content-Range") != "bytes 10-19/5000" || partial.Header.Get("Content-Length") != "10" {
		t.Fatalf("partial HEAD = %d %v", partial.Status, partial.Header)
	}
}

func TestDownloadInlineVersusAttachment(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")

	cases := []struct {
		name  string
		query string
		want  string
		kind  string
	}{
		{"foto.png", "inline=1", "inline", "image/png"},
		{"foto.png", "", "attachment", "image/png"},
		{"foto.png", "inline=0", "attachment", "image/png"},
		{"catatan.txt", "inline=1", "inline", "text/plain; charset=utf-8"},
		{"dokumen.pdf", "inline=1", "inline", "application/pdf"},
		{"video.mp4", "inline=1", "inline", "video/mp4"},
		{"vektor.svg", "inline=1", "attachment", "image/svg+xml"},
		{"halaman.html", "inline=1", "inline", "text/plain; charset=utf-8"},
		{"arsip.zip", "inline=1", "attachment", "application/zip"},
		{"tanpa-ekstensi", "inline=1", "attachment", "application/octet-stream"},
	}

	for _, c := range cases {
		node := alpha.AddFile("", c.name, []byte("<script>alert(1)</script>"), 0)

		res := f.client.Get(downloadURL("h-alpha", node, c.query)).AssertOK()

		disposition := res.Header.Get("Content-Disposition")
		if len(disposition) < len(c.want) || disposition[:len(c.want)] != c.want {
			t.Errorf("%s?%s: disposition = %q, want prefix %q", c.name, c.query, disposition, c.want)
		}

		if got := res.Header.Get("Content-Type"); got != c.kind {
			t.Errorf("%s: content type = %q, want %q", c.name, got, c.kind)
		}

		if res.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: missing nosniff", c.name)
		}
	}
}

func TestDownloadNonASCIIName(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	node := alpha.AddFile("", "Laporan Bulanan é日本.pdf", []byte("isi"), 0)

	res := f.client.Get(downloadURL("h-alpha", node, "")).AssertOK()

	want := `attachment; filename="Laporan Bulanan ___.pdf"; filename*=UTF-8''Laporan%20Bulanan%20%C3%A9%E6%97%A5%E6%9C%AC.pdf`
	if got := res.Header.Get("Content-Disposition"); got != want {
		t.Fatalf("Content-Disposition = %q, want %q", got, want)
	}

	hostile := alpha.AddFile("", "a\"; filename=\"b.exe\r\nX-Evil: 1", []byte("x"), 0)

	res = f.client.Get(downloadURL("h-alpha", hostile, "")).AssertOK()
	if res.Header.Get("X-Evil") != "" {
		t.Fatal("header injection")
	}
}

func TestDownloadClientDisconnectClosesSource(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	node := alpha.AddFile("", "besar.bin", sample(300_000), 0)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	request := httptest.NewRequest(http.MethodGet, downloadURL("h-alpha", node, ""), nil).WithContext(ctx)
	f.client.Do(request)

	deadline := time.Now().Add(2 * time.Second)
	for alpha.opened.Load() != alpha.closed.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	if alpha.opened.Load() != alpha.closed.Load() {
		t.Fatalf("opened %d, closed %d", alpha.opened.Load(), alpha.closed.Load())
	}
}
