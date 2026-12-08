package transfers_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"app/mega"
	"app/pool"
	"app/services"
	"app/tests"
	"app/transfer"
)

type account struct {
	mega.Client
	mu      sync.Mutex
	handle  string
	entries map[string]mega.Entry
	data    map[string][]byte
	moved   []string
}

func newAccount(handle string) *account {
	a := &account{handle: handle, entries: map[string]mega.Entry{}, data: map[string][]byte{}}
	a.entries[handle+"-root"] = mega.Entry{Handle: handle + "-root", Kind: mega.KindRoot}

	return a
}

func (a *account) Handle() string      { return a.handle }
func (a *account) RootHandle() string  { return a.handle + "-root" }
func (a *account) TrashHandle() string { return a.handle + "-trash" }

func (a *account) Entry(handle string) (mega.Entry, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	entry, ok := a.entries[handle]

	return entry, ok
}

func (a *account) Entries(context.Context) ([]mega.Entry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	var out []mega.Entry
	for _, entry := range a.entries {
		out = append(out, entry)
	}

	return out, nil
}

func (a *account) Quota(context.Context) (mega.Quota, error) {
	return mega.Quota{SpaceTotal: 1 << 30}, nil
}

func (a *account) Move(_ context.Context, handle, parent string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.moved = append(a.moved, handle+"->"+parent)

	return nil
}

func (a *account) Open(_ context.Context, handle string, _, _ int64) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(a.data[handle])), nil
}

func (a *account) Upload(_ context.Context, parent, name string, _ int64, body io.Reader, _ func(int64)) (mega.Entry, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return mega.Entry{}, err
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	entry := mega.Entry{Handle: "up-" + name, ParentHandle: parent, Name: name, Kind: mega.KindFile, Size: int64(len(data))}
	a.entries[entry.Handle] = entry
	a.data[entry.Handle] = data

	return entry, nil
}

func (a *account) Trash(context.Context, string) error { return nil }

type accounts map[string]*account

func (f accounts) Get(_ context.Context, id string) (mega.Client, error) {
	a, ok := f[id]
	if !ok {
		return nil, pool.ErrNotFound
	}

	return a, nil
}

func (f accounts) Quota(context.Context, string) (mega.Quota, error) {
	return mega.Quota{SpaceTotal: 1 << 30}, nil
}

func (f accounts) Report(string, error) bool { return false }

func (f accounts) List(context.Context) ([]pool.Info, error) {
	return []pool.Info{{ID: "a", Label: "Satu"}, {ID: "b", Label: "Dua"}}, nil
}

type result struct {
	JobID *string `json:"jobId"`
	Done  bool    `json:"done"`
}

func ref(account, node string) map[string]string {
	return map[string]string{"accountId": account, "nodeId": node}
}

func TestTransferRequiresSession(t *testing.T) {
	tests.New(t).PostJSON("/api/files/transfer", map[string]any{}).AssertUnauthorized()
}

func TestTransferValidation(t *testing.T) {
	client := signedIn(t)

	cases := []map[string]any{
		{"operation": "rename", "items": []any{ref("a", "x")}, "target": map[string]any{"accountId": "a", "folderId": nil}},
		{"operation": "move", "items": []any{}, "target": map[string]any{"accountId": "a", "folderId": nil}},
		{"operation": "move", "items": []any{ref("a", "x")}, "target": map[string]any{"accountId": "", "folderId": nil}},
	}

	for _, body := range cases {
		client.PostJSON("/api/files/transfer", body).AssertStatus(422)
	}

	client.PostJSON("/api/files/transfer", map[string]any{
		"operation": "move",
		"items":     []any{ref("a", "x")},
		"target":    map[string]any{"accountId": "nope", "folderId": nil},
	}).AssertNotFound()
}

func TestTransferSameAccountAndCrossAccount(t *testing.T) {
	client := signedIn(t)
	manager := services.From(client.Context()).Transfers

	a, b := newAccount("a"), newAccount("b")
	a.entries["f1"] = mega.Entry{Handle: "f1", ParentHandle: "a-root", Name: "f.txt", Kind: mega.KindFile, Size: 3}
	a.data["f1"] = []byte("abc")
	manager.UseAccounts(accounts{"a": a, "b": b})

	var same result

	client.PostJSON("/api/files/transfer", map[string]any{
		"operation": "move",
		"items":     []any{ref("a", "f1")},
		"target":    map[string]any{"accountId": "a", "folderId": nil},
	}).AssertOK().AssertJSON(map[string]any{"jobId": nil, "done": true})

	if len(a.moved) != 1 {
		t.Fatalf("moved = %v", a.moved)
	}

	res := client.PostJSON("/api/files/transfer", map[string]any{
		"operation": "copy",
		"items":     []any{ref("a", "f1")},
		"target":    map[string]any{"accountId": "b", "folderId": nil},
	}).AssertOK()

	same = res.JSON[result]()
	if same.JobID == nil || same.Done {
		t.Fatalf("result = %+v", same)
	}

	deadline := time.Now().Add(5 * time.Second)

	for time.Now().Before(deadline) {
		jobs := manager.List()
		if len(jobs) == 1 && jobs[0].Status == "done" {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	jobs := manager.List()
	if len(jobs) != 1 || jobs[0].ID != *same.JobID || jobs[0].Status != "done" || jobs[0].ItemsDone != 1 {
		t.Fatalf("jobs = %+v", jobs)
	}

	if string(b.data["up-f.txt"]) != "abc" {
		t.Fatal("content not transferred")
	}

	var _ transfer.Job
}

func TestTransferFolderIntoItself(t *testing.T) {
	client := signedIn(t)
	a := newAccount("a")
	a.entries["d1"] = mega.Entry{Handle: "d1", ParentHandle: "a-root", Name: "d", Kind: mega.KindFolder}
	services.From(client.Context()).Transfers.UseAccounts(accounts{"a": a})

	client.PostJSON("/api/files/transfer", map[string]any{
		"operation": "move",
		"items":     []any{ref("a", "d1")},
		"target":    map[string]any{"accountId": "a", "folderId": "d1"},
	}).AssertStatus(422)
}

func TestFinishedJobIsPersisted(t *testing.T) {
	client := signedIn(t)
	manager := services.From(client.Context()).Transfers

	handle := manager.Start(client.Context(), transfer.Spec{Operation: "upload", Title: "arsip.zip", BytesTotal: 9})
	handle.Finish(nil)

	client.AssertDatabaseHas("transfer_jobs", map[string]any{"id": handle.ID(), "status": "done", "title": "arsip.zip"})
}

func (a *account) Export(context.Context, string) (mega.FileLink, error) {
	return mega.FileLink{}, errors.New("export not supported by fake")
}
