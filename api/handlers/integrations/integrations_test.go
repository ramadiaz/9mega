package integrations_test

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

type fileResponse struct {
	File struct {
		ExternalID string `json:"externalId"`
		Name       string `json:"name"`
		Path       string `json:"path"`
		Size       int64  `json:"size"`
		MimeType   string `json:"mimeType"`
		CapturedAt int64  `json:"capturedAt"`
	} `json:"file"`
	Duplicate bool `json:"duplicate"`
}

type checkResponse struct {
	Existing []string `json:"existing"`
}

type listResponse struct {
	Files []struct {
		ExternalID string `json:"externalId"`
	} `json:"files"`
	NextCursor *string `json:"nextCursor"`
}

const putPath = "/api/integrations/v1/files/"

func TestRequiresValidToken(t *testing.T) {
	h := newHarness(t)

	h.admin.NewBrowser().Get("/api/integrations/v1/ping").AssertUnauthorized()
	h.admin.NewBrowser().WithToken("9mt_wrong").Get("/api/integrations/v1/ping").AssertUnauthorized()
	h.admin.NewBrowser().WithToken("not-a-token").Post("/api/integrations/v1/files/check", nil).AssertUnauthorized()
	h.device.Get("/api/integrations/v1/ping").AssertOK()
	h.device.Get("/api/integrations/clients").AssertUnauthorized()
}

func TestPutStoresFileInClientFolder(t *testing.T) {
	h := newHarness(t)

	data := bytes.Repeat([]byte{9}, 5000)

	res := h.device.PutBody(putPath+"img-1?name=IMG_0001.jpg&path=2026/12&capturedAt=1765000000", "image/jpeg", data).AssertCreated()

	parsed := res.JSON[fileResponse]()
	if parsed.Duplicate || parsed.File.Name != "IMG_0001.jpg" || parsed.File.Path != "Photos/Phone/2026/12" || parsed.File.Size != 5000 || parsed.File.MimeType != "image/jpeg" || parsed.File.CapturedAt != 1765000000 {
		t.Fatalf("file = %+v", parsed)
	}

	content := h.device.Get("/api/integrations/v1/files/img-1/content").AssertOK()
	if !bytes.Equal([]byte(content.Body), data) {
		t.Fatal("downloaded bytes differ")
	}

	entries, err := h.alpha.Entries(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	names := map[string]bool{}
	for _, entry := range entries {
		names[entry.Name] = true
	}

	for _, want := range []string{"Photos", "Phone", "2026", "12", "IMG_0001.jpg"} {
		if !names[want] {
			t.Fatalf("missing %q in %v", want, names)
		}
	}
}

func TestPutIsIdempotent(t *testing.T) {
	h := newHarness(t)

	data := []byte("hello")

	h.device.PutBody(putPath+"dup-1?name=a.jpg", "image/jpeg", data).AssertCreated()

	again := h.device.PutBody(putPath+"dup-1?name=a.jpg", "image/jpeg", data).AssertOK().JSON[fileResponse]()
	if !again.Duplicate {
		t.Fatalf("expected duplicate, got %+v", again)
	}

	list := h.device.Get("/api/integrations/v1/files").AssertOK().JSON[listResponse]()
	if len(list.Files) != 1 {
		t.Fatalf("files = %d", len(list.Files))
	}
}

func TestSameNameDifferentIdentityGetsSuffix(t *testing.T) {
	h := newHarness(t)

	first := h.device.PutBody(putPath+"id-aaaa1111?name=IMG.jpg&path=x", "image/jpeg", []byte("1")).AssertCreated().JSON[fileResponse]()
	second := h.device.PutBody(putPath+"id-bbbb2222?name=IMG.jpg&path=x", "image/jpeg", []byte("2")).AssertCreated().JSON[fileResponse]()

	if first.File.Name != "IMG.jpg" || second.File.Name == "IMG.jpg" || !strings.HasSuffix(second.File.Name, ".jpg") {
		t.Fatalf("names = %q, %q", first.File.Name, second.File.Name)
	}
}

func TestCheckAndIsolationBetweenClients(t *testing.T) {
	h := newHarness(t)

	h.device.PutBody(putPath+"one?name=a.jpg", "image/jpeg", []byte("1")).AssertCreated()
	h.device.PutBody(putPath+"two?name=b.jpg", "image/jpeg", []byte("2")).AssertCreated()

	check := h.device.PostJSON("/api/integrations/v1/files/check", map[string]any{"externalIds": []string{"one", "two", "three"}}).AssertOK().JSON[checkResponse]()
	if len(check.Existing) != 2 {
		t.Fatalf("existing = %v", check.Existing)
	}

	other := h.other.PostJSON("/api/integrations/v1/files/check", map[string]any{"externalIds": []string{"one", "two"}}).AssertOK().JSON[checkResponse]()
	if len(other.Existing) != 0 {
		t.Fatalf("other client sees %v", other.Existing)
	}

	h.other.Get("/api/integrations/v1/files/one/content").AssertNotFound()
	h.other.Delete("/api/integrations/v1/files/one").AssertNotFound()
	h.device.PostJSON("/api/integrations/v1/files/check", map[string]any{"externalIds": []string{}}).AssertStatus(422)
}

func TestListPagination(t *testing.T) {
	h := newHarness(t)

	for _, id := range []string{"p1", "p2", "p3"} {
		h.device.PutBody(putPath+id+"?name="+id+".jpg", "image/jpeg", []byte(id)).AssertCreated()
	}

	page := h.device.Get("/api/integrations/v1/files?limit=2").AssertOK().JSON[listResponse]()
	if len(page.Files) != 2 || page.NextCursor == nil || page.Files[0].ExternalID != "p3" {
		t.Fatalf("page = %+v", page)
	}

	rest := h.device.Get("/api/integrations/v1/files?limit=2&cursor=" + *page.NextCursor).AssertOK().JSON[listResponse]()
	if len(rest.Files) != 1 || rest.NextCursor != nil || rest.Files[0].ExternalID != "p1" {
		t.Fatalf("rest = %+v", rest)
	}
}

func TestRemoveTrashesAndForgets(t *testing.T) {
	h := newHarness(t)

	h.device.PutBody(putPath+"gone?name=g.jpg", "image/jpeg", []byte("x")).AssertCreated()
	h.device.Delete("/api/integrations/v1/files/gone").AssertOK()
	h.device.Get("/api/integrations/v1/files/gone/content").AssertNotFound()

	check := h.device.PostJSON("/api/integrations/v1/files/check", map[string]any{"externalIds": []string{"gone"}}).AssertOK().JSON[checkResponse]()
	if len(check.Existing) != 0 {
		t.Fatalf("existing = %v", check.Existing)
	}
}

func TestValidation(t *testing.T) {
	h := newHarness(t)

	h.device.PutBody(putPath+"bad%20id?name=a.jpg", "image/jpeg", []byte("x")).AssertStatus(422)
	h.device.PutBody(putPath+"ok?name=", "image/jpeg", []byte("x")).AssertStatus(422)
	h.device.PutBody(putPath+"ok?name=a/b.jpg", "image/jpeg", []byte("x")).AssertStatus(422)
	h.device.PutBody(putPath+"ok?name=a.jpg&path=../etc", "image/jpeg", []byte("x")).AssertStatus(422)
}

func TestRevokedTokenStopsWorking(t *testing.T) {
	h := newHarness(t)

	list := h.admin.Get("/api/integrations/clients").AssertOK().JSON[struct {
		Clients []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"clients"`
	}]()

	var id string

	for _, client := range list.Clients {
		if client.Name == "Photos" {
			id = client.ID
		}
	}

	h.device.Get("/api/integrations/v1/ping").AssertOK()
	h.admin.Delete("/api/integrations/clients/" + id).AssertOK()
	h.device.Get("/api/integrations/v1/ping").AssertUnauthorized()
}

type initResponse struct {
	Duplicate bool   `json:"duplicate"`
	SessionID string `json:"sessionId"`
	UploadURL string `json:"uploadUrl"`
	Name      string `json:"name"`
}

type directResponse struct {
	URL  string `json:"url"`
	Key  string `json:"key"`
	Size int64  `json:"size"`
}

func completion() map[string]string {
	encode := base64.RawURLEncoding.EncodeToString

	return map[string]string{
		"completion": "token-selesai",
		"key":        encode(bytes.Repeat([]byte{1}, 16)),
		"nonce":      encode(bytes.Repeat([]byte{2}, 8)),
		"mac":        encode(bytes.Repeat([]byte{3}, 8)),
	}
}

func TestDirectUploadFlow(t *testing.T) {
	h := newHarness(t)

	started := h.device.PostJSON("/api/integrations/v1/files/dir-1/init", map[string]any{"name": "foto.jpg", "path": "2026/12", "size": 4096, "capturedAt": 1765000000}).AssertCreated().JSON[initResponse]()
	if started.Duplicate || started.SessionID == "" || started.UploadURL == "" || started.Name != "foto.jpg" {
		t.Fatalf("init = %+v", started)
	}

	h.device.PostJSON("/api/integrations/v1/files/dir-1/init", map[string]any{"name": "foto.jpg", "size": 4096}).AssertStatus(409)
	h.other.PatchJSON("/api/integrations/v1/uploads/"+started.SessionID, map[string]int64{"bytesDone": 1}).AssertNotFound()
	h.device.PatchJSON("/api/integrations/v1/uploads/"+started.SessionID, map[string]int64{"bytesDone": 2048}).AssertOK()

	done := h.device.PostJSON("/api/integrations/v1/uploads/"+started.SessionID+"/complete", completion()).AssertCreated().JSON[fileResponse]()
	if done.File.Name != "foto.jpg" || done.File.Path != "Photos/Phone/2026/12" || done.File.CapturedAt != 1765000000 || done.File.MimeType != "image/jpeg" {
		t.Fatalf("file = %+v", done)
	}

	h.device.PostJSON("/api/integrations/v1/uploads/"+started.SessionID+"/complete", completion()).AssertNotFound()

	again := h.device.PostJSON("/api/integrations/v1/files/dir-1/init", map[string]any{"name": "foto.jpg", "size": 4096}).AssertOK().JSON[initResponse]()
	if !again.Duplicate {
		t.Fatalf("expected duplicate, got %+v", again)
	}

	info := h.device.Get("/api/integrations/v1/files/dir-1/direct").AssertOK().JSON[directResponse]()
	if info.URL == "" || info.Key == "" {
		t.Fatalf("direct = %+v", info)
	}

	h.other.Get("/api/integrations/v1/files/dir-1/direct").AssertNotFound()
}

func TestDirectUploadCancelAndBadCompletion(t *testing.T) {
	h := newHarness(t)

	first := h.device.PostJSON("/api/integrations/v1/files/c-1/init", map[string]any{"name": "a.jpg", "size": 10}).AssertCreated().JSON[initResponse]()
	h.device.Delete("/api/integrations/v1/uploads/" + first.SessionID).AssertOK()
	h.device.PostJSON("/api/integrations/v1/uploads/"+first.SessionID+"/complete", completion()).AssertNotFound()

	second := h.device.PostJSON("/api/integrations/v1/files/c-1/init", map[string]any{"name": "a.jpg", "size": 10}).AssertCreated().JSON[initResponse]()
	h.device.PostJSON("/api/integrations/v1/uploads/"+second.SessionID+"/complete", map[string]string{"completion": "x", "key": "bad", "nonce": "bad", "mac": "bad"}).AssertStatus(422)

	check := h.device.PostJSON("/api/integrations/v1/files/check", map[string]any{"externalIds": []string{"c-1"}}).AssertOK().JSON[checkResponse]()
	if len(check.Existing) != 0 {
		t.Fatalf("existing = %v", check.Existing)
	}

	h.device.PostJSON("/api/integrations/v1/files/c-2/init", map[string]any{"name": "a.jpg", "size": -1}).AssertStatus(422)
	h.device.PostJSON("/api/integrations/v1/files/c-2/init", map[string]any{"name": "a/b.jpg", "size": 1}).AssertStatus(422)
}

func TestInvalidTokensAreThrottled(t *testing.T) {
	h := newHarness(t)

	bad := h.admin.NewBrowser().WithToken("9mt_wrong")

	for range 20 {
		bad.Get("/api/integrations/v1/ping").AssertUnauthorized()
	}

	bad.Get("/api/integrations/v1/ping").AssertStatus(429)
	h.device.Get("/api/integrations/v1/ping").AssertOK()
}
