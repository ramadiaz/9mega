package mega

import (
	"bytes"
	"crypto/aes"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func manualUpload(t *testing.T, c Client, size int, data []byte, parent, name string) Entry {
	t.Helper()
	ticket, err := c.PrepareUpload(t.Context(), int64(size))
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 16)
	nonce := make([]byte, 8)
	rand.Read(key)
	rand.Read(nonce)
	block, _ := aes.NewCipher(key)
	mac := newFileMAC(block, nonce, int64(size))
	var completion []byte
	post := func(pos int64, body []byte) {
		resp, err := http.Post(fmt.Sprintf("%s/%d", ticket.URL, pos), "application/octet-stream", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if len(b) > 0 {
			completion = b
		}
	}
	if size == 0 {
		post(0, nil)
	}
	for _, ch := range chunkLayout(int64(size)) {
		plain := append([]byte(nil), data[ch.position:ch.position+int64(ch.size)]...)
		mac.Write(plain)
		ctrStream(block, nonce, ch.position).XORKeyStream(plain, plain)
		post(ch.position, plain)
	}
	sum, err := mac.Sum()
	if err != nil {
		t.Fatal(err)
	}
	e, err := c.FinishUpload(t.Context(), parent, name, FinishedUpload{Completion: string(completion), Key: key, Nonce: nonce, MAC: sum})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestPrepareFinishUploadRoundTrip(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	for _, size := range []int{0, 1, 17, 131073, 3<<20 + 5} {
		data := make([]byte, size)
		rand.Read(data)
		e := manualUpload(t, c, size, data, c.RootHandle(), "direct.bin")
		if e.Size != int64(size) || e.Name != "direct.bin" {
			t.Fatalf("size %d: %+v", size, e)
		}
		rc, err := c.Open(t.Context(), e.Handle, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(rc)
		rc.Close()
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("size %d mismatch: %v", size, err)
		}
	}
}

func TestPrepareUploadForcesHTTPS(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	acc := c.(*account)
	acc.api.https = true
	ticket, err := c.PrepareUpload(t.Context(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ticket.URL, "https://") {
		t.Fatal(ticket.URL)
	}
	if f.lastCmd("u")["ssl"] != float64(2) {
		t.Fatalf("%v", f.lastCmd("u"))
	}
}

func TestFinishUploadValidation(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	good := FinishedUpload{Completion: "x", Key: make([]byte, 16), Nonce: make([]byte, 8), MAC: make([]byte, 8)}
	cases := map[string]FinishedUpload{
		"key":        {Completion: "x", Key: make([]byte, 15), Nonce: good.Nonce, MAC: good.MAC},
		"nonce":      {Completion: "x", Key: good.Key, Nonce: make([]byte, 7), MAC: good.MAC},
		"mac":        {Completion: "x", Key: good.Key, Nonce: good.Nonce, MAC: make([]byte, 9)},
		"completion": {Key: good.Key, Nonce: good.Nonce, MAC: good.MAC},
	}
	for name, fin := range cases {
		if _, err := c.FinishUpload(t.Context(), c.RootHandle(), "a", fin); err == nil {
			t.Fatalf("%s must be rejected", name)
		}
	}
	if _, err := c.FinishUpload(t.Context(), c.RootHandle(), " ", good); err == nil {
		t.Fatal("empty name")
	}
	if f.lastCmd("p") != nil {
		t.Fatal("no p expected")
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	data := make([]byte, 1<<20+77)
	rand.Read(data)
	src, _ := uploadBytes(t, c, c.RootHandle(), "orig.bin", data)
	dir, err := c.CreateFolder(t.Context(), c.RootHandle(), "tujuan")
	if err != nil {
		t.Fatal(err)
	}
	link, err := c.Export(t.Context(), src.Handle)
	if err != nil {
		t.Fatal(err)
	}
	if !link.Created || link.PublicHandle == "" || len(link.Key) != 32 || link.Name != "orig.bin" || link.Size != int64(len(data)) {
		t.Fatalf("%+v", link)
	}
	again, err := c.Export(t.Context(), src.Handle)
	if err != nil || again.Created || again.PublicHandle != link.PublicHandle {
		t.Fatalf("%+v %v", again, err)
	}
	if e, _ := c.Entry(src.Handle); !e.Shared {
		t.Fatal("shared flag")
	}
	link.Name = "salinan.bin"
	out, err := c.Import(t.Context(), dir.Handle, []FileLink{link})
	if err != nil || len(out) != 1 {
		t.Fatalf("%v %v", out, err)
	}
	if out[0].Name != "salinan.bin" || out[0].ParentHandle != dir.Handle || out[0].Size != int64(len(data)) || out[0].Handle == src.Handle {
		t.Fatalf("%+v", out[0])
	}
	if out[0].Shared {
		t.Fatal("imported node must not look shared")
	}
	cmd := f.lastCmd("p")
	if _, has := cmd["sm"]; has {
		t.Fatal("sm must not be sent")
	}
	n := cmd["n"].([]any)[0].(map[string]any)
	if n["ph"] != link.PublicHandle || n["t"] != float64(0) || n["a"] == "" || n["k"] == "" {
		t.Fatalf("%v", n)
	}
	rc, err := c.Open(t.Context(), out[0].Handle, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("import content: %v", err)
	}
	if err := c.Unshare(t.Context(), src.Handle); err != nil {
		t.Fatal(err)
	}
	if e, _ := c.Entry(src.Handle); e.Shared {
		t.Fatal("still shared")
	}
}

func TestExportImportErrors(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	dir, _ := c.CreateFolder(t.Context(), c.RootHandle(), "d")
	if _, err := c.Export(t.Context(), dir.Handle); err == nil {
		t.Fatal("folder export")
	}
	if _, err := c.Export(t.Context(), "NOPE"); err == nil {
		t.Fatal("missing export")
	}
	if _, err := c.Import(t.Context(), dir.Handle, []FileLink{{PublicHandle: "x", Key: make([]byte, 5), Name: "a"}}); err == nil {
		t.Fatal("bad key")
	}
	if _, err := c.Import(t.Context(), "NOPE", []FileLink{{PublicHandle: "x", Key: make([]byte, 32), Name: "a"}}); err == nil {
		t.Fatal("bad parent")
	}
	if out, err := c.Import(t.Context(), dir.Handle, nil); err != nil || out != nil {
		t.Fatal("empty import")
	}
}

func TestDownloadInfo(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	data := make([]byte, 5000)
	rand.Read(data)
	e, _ := uploadBytes(t, c, c.RootHandle(), "dl.bin", data)
	acc := c.(*account)
	acc.api.https = true
	info, err := c.DownloadInfo(t.Context(), e.Handle)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(info.URL, "https://") || info.Size != 5000 || info.Name != "dl.bin" || len(info.Key) != 32 {
		t.Fatalf("%+v", info)
	}
	n, _ := acc.lookup(e.Handle)
	if !bytes.Equal(info.Key, n.key) {
		t.Fatal("key")
	}
	acc.api.https = false
	info, _ = c.DownloadInfo(t.Context(), e.Handle)
	key, nonce, _, err := splitFileKey(info.Key)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := aes.NewCipher(key)
	start := int64(1008)
	resp, err := http.Get(fmt.Sprintf("%s/%d-%d", info.URL, start, info.Size-1))
	if err != nil {
		t.Fatal(err)
	}
	ct, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	ctrStream(block, nonce, start).XORKeyStream(ct, ct)
	if !bytes.Equal(ct, data[start:]) {
		t.Fatal("manual decrypt mismatch")
	}
	dir, _ := c.CreateFolder(t.Context(), c.RootHandle(), "d")
	if _, err := c.DownloadInfo(t.Context(), dir.Handle); err == nil {
		t.Fatal("folder must be rejected")
	}
	if _, err := c.DownloadInfo(t.Context(), "NOPE"); err == nil {
		t.Fatal("missing")
	}
}
