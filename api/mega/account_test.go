package mega

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func sampleKeys(t *testing.T) (*tree, []byte) {
	master := bytes.Repeat([]byte{7}, 16)
	block, err := aes.NewCipher(master)
	if err != nil {
		t.Fatal(err)
	}
	return newTree("U1", block), master
}

func encNode(t *testing.T, tr *tree, h, parent string, kind int, name string, extra map[string]any) fsNode {
	key := make([]byte, 16)
	if kind == 0 {
		key = make([]byte, 32)
	}
	rand.Read(key)
	ak := key
	if kind == 0 {
		ak, _, _, _ = splitFileKey(key)
	}
	attrs := map[string]any{"n": name}
	for k, v := range extra {
		attrs[k] = v
	}
	enc, err := encryptAttrs(ak, attrs)
	if err != nil {
		t.Fatal(err)
	}
	ek, _ := ecbEncrypt(tr.master, key)
	return fsNode{Hash: h, Parent: parent, User: tr.user, T: kind, Attr: enc, Key: tr.user + ":" + b64enc(ek), Ts: 10, Sz: 5}
}

func TestTreeBuildAndEntries(t *testing.T) {
	tr, _ := sampleKeys(t)
	tr.mu.Lock()
	tr.addLocked(fsNode{Hash: "ROOT", T: 2})
	tr.addLocked(fsNode{Hash: "TRSH", T: 4})
	tr.addLocked(encNode(t, tr, "DIR1", "ROOT", 1, "Docs", nil))
	f := encNode(t, tr, "FIL1", "DIR1", 0, "a.txt", map[string]any{"fav": 1})
	f.Ph = json.RawMessage(`"PUBHANDLE"`)
	tr.addLocked(f)
	tr.addLocked(encNode(t, tr, "FIL2", "ROOT", 0, "b.txt", nil))
	tr.mu.Unlock()

	n1, _ := tr.get("FIL1")
	if n1.name != "a.txt" || !n1.favorite() || n1.ph != "PUBHANDLE" {
		t.Fatalf("%+v", n1)
	}
	n2, _ := tr.get("FIL2")
	if n2.favorite() || n2.ph != "" {
		t.Fatalf("%+v", n2)
	}
	tr.mu.RLock()
	e := tr.entryLocked(tr.nodes["FIL1"])
	root := tr.root
	trash := tr.trash
	tr.mu.RUnlock()
	if !e.Favorite || !e.Shared || e.Kind != KindFile || e.ParentHandle != "DIR1" || e.Name != "a.txt" {
		t.Fatalf("%+v", e)
	}
	if root != "ROOT" || trash != "TRSH" {
		t.Fatal("special folders")
	}
}

func TestTreeIgnoresForeignKeyButKeepsPlaceholder(t *testing.T) {
	tr, _ := sampleKeys(t)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	f := encNode(t, tr, "X1", "ROOT", 1, "x", nil)
	f.Key = "OTHERUSER:" + f.Key[len(tr.user)+1:]
	if _, err := tr.addLocked(f); err == nil {
		t.Fatal("foreign key must fail")
	}
}

func TestApplyEvents(t *testing.T) {
	tr, _ := sampleKeys(t)
	tr.mu.Lock()
	tr.addLocked(fsNode{Hash: "ROOT", T: 2})
	tr.addLocked(fsNode{Hash: "TRSH", T: 4})
	dir := encNode(t, tr, "DIR1", "ROOT", 1, "Docs", nil)
	tr.addLocked(dir)
	tr.mu.Unlock()

	var ev scEvent
	newNode := encNode(t, tr, "FIL1", "DIR1", 0, "new.txt", nil)
	body, _ := json.Marshal(map[string]any{"a": "t", "t": map[string]any{"f": []fsNode{newNode}}})
	json.Unmarshal(body, &ev)
	if !tr.applyEvent(ev) {
		t.Fatal("t must change")
	}
	if n, ok := tr.get("FIL1"); !ok || n.name != "new.txt" || n.parent != "DIR1" {
		t.Fatal("node not added")
	}

	n, _ := tr.get("FIL1")
	ak := n.attrKey()
	at, _ := encryptAttrs(ak, map[string]any{"n": "renamed.txt", "fav": 1})
	ev = scEvent{Cmd: "u", N: "FIL1", At: at, Ts: 99}
	if !tr.applyEvent(ev) {
		t.Fatal("u must change")
	}
	n, _ = tr.get("FIL1")
	if n.name != "renamed.txt" || !n.favorite() || n.ts != 99 {
		t.Fatalf("%+v", n)
	}

	if tr.applyEvent(scEvent{Cmd: "d", N: "FIL1", Moved: 1}) {
		t.Fatal("moved delete is not a change")
	}
	if _, ok := tr.get("FIL1"); !ok {
		t.Fatal("moved delete must keep node")
	}

	moved := encNode(t, tr, "FIL1", "TRSH", 0, "renamed.txt", nil)
	tr.applyEvent(scEvent{Cmd: "t", T: struct {
		F []fsNode `json:"f"`
	}{F: []fsNode{moved}}})
	if n, _ := tr.get("FIL1"); n.parent != "TRSH" {
		t.Fatal("re-add must reparent")
	}

	tr.applyEvent(scEvent{Cmd: "ph", H: "FIL1", Ph: "PUBX"})
	if n, _ := tr.get("FIL1"); n.ph != "PUBX" {
		t.Fatal("ph add")
	}
	tr.applyEvent(scEvent{Cmd: "ph", H: "FIL1", D: 1})
	if n, _ := tr.get("FIL1"); n.ph != "" {
		t.Fatal("ph remove")
	}

	tr.applyEvent(scEvent{Cmd: "s2", N: "DIR1", U: "EXP", R: json.RawMessage("0")})
	if n, _ := tr.get("DIR1"); n.ph == "" {
		t.Fatal("s2 export must mark shared")
	}
	tr.applyEvent(scEvent{Cmd: "s2", N: "DIR1", U: "EXP", R: json.RawMessage(`""`)})
	if n, _ := tr.get("DIR1"); n.ph != "" {
		t.Fatal("s2 revoke must clear shared")
	}

	child := encNode(t, tr, "FIL3", "DIR1", 0, "c.txt", nil)
	tr.applyEvent(scEvent{Cmd: "t", T: struct {
		F []fsNode `json:"f"`
	}{F: []fsNode{child}}})
	if !tr.applyEvent(scEvent{Cmd: "d", N: "DIR1"}) {
		t.Fatal("d must change")
	}
	if _, ok := tr.get("DIR1"); ok {
		t.Fatal("deleted")
	}
	if _, ok := tr.get("FIL3"); ok {
		t.Fatal("children removed with parent")
	}
	if tr.applyEvent(scEvent{Cmd: "fa"}) {
		t.Fatal("unrelated event")
	}
}

func TestFakeServerLoginAndEntries(t *testing.T) {
	f := newFakeMega(t)
	c, sess := f.login(t)
	if c.Handle() != f.user || c.Email() != "user@example.test" {
		t.Fatalf("%s %s", c.Handle(), c.Email())
	}
	if sess.SessionID == "" || !bytes.Equal(sess.MasterKey, f.master) {
		t.Fatal("session not returned")
	}
	if c.RootHandle() != "ROOT0001" || c.TrashHandle() != "TRSH0001" {
		t.Fatal("special handles")
	}
	q, err := c.Quota(t.Context())
	if err != nil || q.SpaceTotal != 1000 || q.SpaceUsed != 10 || q.BandwidthTotal != 500 || q.BandwidthUsed != 12 || q.Plan != "Free" {
		t.Fatalf("%+v %v", q, err)
	}
	restored, err := f.dialer().Restore(t.Context(), "user@example.test", sess)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	entries, err := restored.Entries(t.Context())
	if err != nil || len(entries) != 3 {
		t.Fatalf("%v %v", entries, err)
	}
}

func TestLoginWrongPassword(t *testing.T) {
	f := newFakeMega(t)
	_, _, err := f.dialer().Login(t.Context(), "u@x.test", "wrong", "")
	if !errors.Is(err, ENOENT) {
		t.Fatalf("got %v", err)
	}
	if _, _, err := f.dialer().Login(t.Context(), "", "x", ""); !errors.Is(err, EARGS) {
		t.Fatal("empty email")
	}
	if _, err := f.dialer().Restore(t.Context(), "u", Session{}); !errors.Is(err, EARGS) {
		t.Fatal("empty session")
	}
}

func TestLoginSolvesHashcash(t *testing.T) {
	f := newFakeMega(t)
	f.hashcashOn = true
	c, _ := f.login(t)
	if c.Handle() != f.user {
		t.Fatal("login after hashcash failed")
	}
	f.mu.Lock()
	seen := f.hashcashSeen
	f.mu.Unlock()
	if seen == "" {
		t.Fatal("hashcash header never sent")
	}
}

func uploadBytes(t *testing.T, c Client, parent, name string, data []byte) (Entry, []int64) {
	var progress []int64
	e, err := c.Upload(t.Context(), parent, name, int64(len(data)), bytes.NewReader(data), func(d int64) { progress = append(progress, d) })
	if err != nil {
		t.Fatal(err)
	}
	return e, progress
}

func TestUploadOpenRoundTrip(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	for _, size := range []int{0, 1, 15, 16, 17, 131072, 131073, 1 << 20, 3<<20 + 123} {
		data := make([]byte, size)
		rand.Read(data)
		e, progress := uploadBytes(t, c, c.RootHandle(), "file.bin", data)
		if e.Size != int64(size) || e.Name != "file.bin" || e.Kind != KindFile {
			t.Fatalf("size %d: %+v", size, e)
		}
		if size > 0 && (len(progress) == 0 || progress[len(progress)-1] != int64(size)) {
			t.Fatalf("progress %v", progress)
		}
		f.mu.Lock()
		stored := f.nodes[e.Handle].Data
		f.mu.Unlock()
		if size > 16 && bytes.Equal(stored, data) {
			t.Fatal("storage must hold ciphertext")
		}
		rc, err := c.Open(t.Context(), e.Handle, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		if !bytes.Equal(got, data) {
			t.Fatalf("size %d mismatch", size)
		}
	}
}

func TestOpenRanges(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	data := make([]byte, 600*1024+5)
	rand.Read(data)
	e, _ := uploadBytes(t, c, c.RootHandle(), "r.bin", data)
	cases := [][2]int64{{0, 10}, {1, 1}, {15, 2}, {16, 16}, {17, 1000}, {131071, 3}, {393216, 50000}, {int64(len(data)) - 1, 1}, {100, 0}, {int64(len(data)) - 20, 100}, {int64(len(data)), 0}}
	for _, r := range cases {
		off, length := r[0], r[1]
		rc, err := c.Open(t.Context(), e.Handle, off, length)
		if err != nil {
			t.Fatalf("%v: %v", r, err)
		}
		got, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("%v: %v", r, err)
		}
		end := int64(len(data))
		if length > 0 && off+length < end {
			end = off + length
		}
		if !bytes.Equal(got, data[off:end]) {
			t.Fatalf("%v: got %d bytes want %d", r, len(got), end-off)
		}
	}
	if _, err := c.Open(t.Context(), e.Handle, int64(len(data))+1, 0); !errors.Is(err, ERANGE) {
		t.Fatalf("got %v", err)
	}
	if _, err := c.Open(t.Context(), c.RootHandle(), 0, 0); err == nil {
		t.Fatal("folder open must fail")
	}
	if _, err := c.Open(t.Context(), "nope", 0, 0); !errors.Is(err, ENOENT) {
		t.Fatal("missing node")
	}
}

func TestOpenDetectsCorruption(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	data := make([]byte, 300000)
	rand.Read(data)
	e, _ := uploadBytes(t, c, c.RootHandle(), "c.bin", data)
	f.mu.Lock()
	f.nodes[e.Handle].Data[200000] ^= 0xff
	f.mu.Unlock()
	rc, err := c.Open(t.Context(), e.Handle, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	_, err = io.ReadAll(rc)
	if !errors.Is(err, EMACMISMATCH) {
		t.Fatalf("got %v", err)
	}
	rc2, _ := c.Open(t.Context(), e.Handle, 10, 100)
	got, err := io.ReadAll(rc2)
	rc2.Close()
	if err != nil || !bytes.Equal(got, data[10:110]) {
		t.Fatal("partial reads skip MAC verification")
	}
}

type countingReader struct {
	r    io.Reader
	read atomic.Int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read.Add(int64(n))
	return n, err
}

func TestUploadStreamsWithBoundedReadAhead(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	size := int64(24 << 20)
	src := &countingReader{r: io.LimitReader(zeroSource{}, size)}
	var worst int64
	_, err := c.Upload(t.Context(), c.RootHandle(), "big.bin", size, src, func(done int64) {
		if ahead := src.read.Load() - done; ahead > worst {
			worst = ahead
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if src.read.Load() != size {
		t.Fatalf("read %d", src.read.Load())
	}
	if worst > maxChunk {
		t.Fatalf("read ahead %d exceeds one chunk", worst)
	}
}

type zeroSource struct{}

func (zeroSource) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(i)
	}
	return len(p), nil
}

func TestUploadShortBodyAndCancel(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	_, err := c.Upload(t.Context(), c.RootHandle(), "short", 100, bytes.NewReader(make([]byte, 50)), nil)
	if err == nil {
		t.Fatal("short body must fail")
	}
	ctx, cancel := context.WithCancel(t.Context())
	calls := 0
	_, err = c.Upload(ctx, c.RootHandle(), "cancel", 2<<20, io.LimitReader(zeroSource{}, 2<<20), func(int64) {
		calls++
		cancel()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls %d", calls)
	}
	if _, err := c.Upload(t.Context(), "missing", "x", 0, bytes.NewReader(nil), nil); !errors.Is(err, ENOENT) {
		t.Fatal("missing parent")
	}
	if _, err := c.Upload(t.Context(), c.RootHandle(), " ", 0, bytes.NewReader(nil), nil); !errors.Is(err, EARGS) {
		t.Fatal("blank name")
	}
}

func TestOperations(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	ctx := t.Context()
	root := c.RootHandle()

	docs, err := c.CreateFolder(ctx, root, "Docs")
	if err != nil || docs.Kind != KindFolder || docs.Name != "Docs" || docs.ParentHandle != root {
		t.Fatalf("%+v %v", docs, err)
	}
	other, _ := c.CreateFolder(ctx, root, "Other")
	data := []byte("hello world, this is a file")
	file, _ := uploadBytes(t, c, docs.Handle, "a.txt", data)

	renamed, err := c.Rename(ctx, file.Handle, "b.txt")
	if err != nil || renamed.Name != "b.txt" {
		t.Fatalf("%+v %v", renamed, err)
	}
	fav, err := c.SetFavorite(ctx, file.Handle, true)
	if err != nil || !fav.Favorite {
		t.Fatalf("%+v %v", fav, err)
	}
	fav, err = c.SetFavorite(ctx, file.Handle, false)
	if err != nil || fav.Favorite {
		t.Fatalf("%+v %v", fav, err)
	}

	if err := c.Move(ctx, file.Handle, other.Handle); err != nil {
		t.Fatal(err)
	}
	if e, _ := c.Entry(file.Handle); e.ParentHandle != other.Handle {
		t.Fatal("move not applied")
	}
	if err := c.Move(ctx, other.Handle, other.Handle); !errors.Is(err, ECIRCULAR) {
		t.Fatalf("got %v", err)
	}
	if err := c.Move(ctx, docs.Handle, file.Handle); err == nil {
		t.Fatal("move into file must fail")
	}

	if err := c.Trash(ctx, file.Handle); err != nil {
		t.Fatal(err)
	}
	if e, _ := c.Entry(file.Handle); e.ParentHandle != c.TrashHandle() {
		t.Fatal("not trashed")
	}
	f.mu.Lock()
	attr := f.nodes[file.Handle].Attr
	f.mu.Unlock()
	n, _ := c.(*account).tree.get(file.Handle)
	attrs, err := decryptAttrs(n.attrKey(), attr)
	if err != nil || attrs["rr"] != other.Handle {
		t.Fatalf("rr attr: %v %v", attrs, err)
	}
	if err := c.Restore(ctx, file.Handle); err != nil {
		t.Fatal(err)
	}
	if e, _ := c.Entry(file.Handle); e.ParentHandle != other.Handle {
		t.Fatalf("restore went to %s", e.ParentHandle)
	}
	n, _ = c.(*account).tree.get(file.Handle)
	if _, has := n.attrs["rr"]; has {
		t.Fatal("rr must be cleared after restore")
	}
	if err := c.Restore(ctx, file.Handle); err == nil {
		t.Fatal("restore of non-trashed node must fail")
	}

	if err := c.Trash(ctx, other.Handle); err != nil {
		t.Fatal(err)
	}
	if err := c.Destroy(ctx, other.Handle); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Entry(other.Handle); ok {
		t.Fatal("destroyed")
	}
	if _, ok := c.Entry(file.Handle); ok {
		t.Fatal("children destroyed with folder")
	}
	if err := c.Destroy(ctx, "nope"); !errors.Is(err, ENOENT) {
		t.Fatal("missing")
	}
}

func TestRestoreFallsBackToRoot(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	ctx := t.Context()
	dir, _ := c.CreateFolder(ctx, c.RootHandle(), "D")
	file, _ := uploadBytes(t, c, dir.Handle, "x", []byte("x"))
	if err := c.Trash(ctx, file.Handle); err != nil {
		t.Fatal(err)
	}
	if err := c.Trash(ctx, dir.Handle); err != nil {
		t.Fatal(err)
	}
	if err := c.Restore(ctx, file.Handle); err != nil {
		t.Fatal(err)
	}
	if e, _ := c.Entry(file.Handle); e.ParentHandle != c.RootHandle() {
		t.Fatalf("parent in trash must fall back to root, got %s", e.ParentHandle)
	}
}

func TestCopyWithinRecursive(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	ctx := t.Context()
	root := c.RootHandle()
	src, _ := c.CreateFolder(ctx, root, "Src")
	sub, _ := c.CreateFolder(ctx, src.Handle, "Sub")
	data := []byte("copy me please, 0123456789")
	file, _ := uploadBytes(t, c, sub.Handle, "f.txt", data)
	c.SetFavorite(ctx, file.Handle, true)
	dst, _ := c.CreateFolder(ctx, root, "Dst")

	copied, err := c.CopyWithin(ctx, src.Handle, dst.Handle)
	if err != nil || copied.Name != "Src" || copied.ParentHandle != dst.Handle || copied.Handle == src.Handle {
		t.Fatalf("%+v %v", copied, err)
	}
	cmd := f.lastCmd("p")
	if cmd["t"] != dst.Handle {
		t.Fatalf("%v", cmd)
	}
	if len(cmd["n"].([]any)) != 3 {
		t.Fatal("must copy whole subtree")
	}

	all, _ := c.Entries(ctx)
	byParent := map[string][]Entry{}
	for _, e := range all {
		byParent[e.ParentHandle] = append(byParent[e.ParentHandle], e)
	}
	copiedSub := byParent[copied.Handle]
	if len(copiedSub) != 1 || copiedSub[0].Name != "Sub" {
		t.Fatalf("%v", copiedSub)
	}
	copiedFiles := byParent[copiedSub[0].Handle]
	if len(copiedFiles) != 1 || copiedFiles[0].Name != "f.txt" || copiedFiles[0].Favorite {
		t.Fatalf("%v", copiedFiles)
	}
	rc, err := c.Open(ctx, copiedFiles[0].Handle, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("copy content %q %v", got, err)
	}

	origNode, _ := c.(*account).tree.get(sub.Handle)
	newNode, _ := c.(*account).tree.get(copiedSub[0].Handle)
	if bytes.Equal(origNode.key, newNode.key) {
		t.Fatal("copied folder must get a new key")
	}
	origFile, _ := c.(*account).tree.get(file.Handle)
	newFile, _ := c.(*account).tree.get(copiedFiles[0].Handle)
	if !bytes.Equal(origFile.key, newFile.key) {
		t.Fatal("copied file keeps its key")
	}
	if _, err := c.CopyWithin(ctx, src.Handle, sub.Handle); !errors.Is(err, ECIRCULAR) {
		t.Fatalf("got %v", err)
	}
}

func TestShareUnshare(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	ctx := t.Context()
	file, _ := uploadBytes(t, c, c.RootHandle(), "s.txt", []byte("share"))
	link, err := c.Share(ctx, file.Handle)
	if err != nil || len(link) < 20 || link[:24] != "https://mega.nz/file/PUB" {
		t.Fatalf("%q %v", link, err)
	}
	if e, _ := c.Entry(file.Handle); !e.Shared {
		t.Fatal("must be shared")
	}
	if err := c.Unshare(ctx, file.Handle); err != nil {
		t.Fatal(err)
	}
	if e, _ := c.Entry(file.Handle); e.Shared {
		t.Fatal("must be unshared")
	}
	if cmd := f.lastCmd("l"); cmd["d"] != float64(1) {
		t.Fatalf("%v", cmd)
	}

	dir, _ := c.CreateFolder(ctx, c.RootHandle(), "Pub")
	folderLink, err := c.Share(ctx, dir.Handle)
	if err != nil || len(folderLink) < 20 || folderLink[:26] != "https://mega.nz/folder/PUB" {
		t.Fatalf("%q %v", folderLink, err)
	}
	s2 := f.lastCmd("s2")
	if s2 == nil || s2["ok"] == nil || s2["ha"] == nil {
		t.Fatalf("%v", s2)
	}
	if err := c.Unshare(ctx, dir.Handle); err != nil {
		t.Fatal(err)
	}
	if s2 := f.lastCmd("s2"); s2["ha"] != "" {
		t.Fatalf("%v", s2)
	}
}

func TestEventsNotifyAndClose(t *testing.T) {
	f := newFakeMega(t)
	before := runtime.NumGoroutine()
	c, _ := f.login(t)
	var fired atomic.Int32
	c.OnChange(func() { fired.Add(1) })

	acc := c.(*account)
	ev := encNode(t, acc.tree, "EVNODE01", "ROOT0001", 1, "FromEvent", nil)
	body, _ := json.Marshal(map[string]any{"sn": "SN2", "a": []any{map[string]any{"a": "t", "t": map[string]any{"f": []fsNode{ev}}}}})
	f.sc <- string(body)
	deadline := time.Now().Add(3 * time.Second)
	for fired.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if fired.Load() == 0 {
		t.Fatal("listener not called")
	}
	if e, ok := c.Entry("EVNODE01"); !ok || e.Name != "FromEvent" {
		t.Fatal("event not applied")
	}

	done := make(chan struct{})
	go func() { c.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not stop the poller")
	}
	c.Close()
	time.Sleep(50 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > before+2 {
		t.Fatalf("goroutines leaked: before %d after %d", before, after)
	}
}

func TestApplyBatchWaitAndErrors(t *testing.T) {
	tr, _ := sampleKeys(t)
	acc := &account{tree: tr}
	if _, err := acc.applyBatch(t.Context(), []byte("-15")); !errors.Is(err, ESID) {
		t.Fatalf("got %v", err)
	}
	if _, err := acc.applyBatch(t.Context(), []byte("not json")); err == nil {
		t.Fatal("bad response")
	}
	changed, err := acc.applyBatch(t.Context(), []byte(`{"sn":"X","a":[{"a":"fa"}]}`))
	if err != nil || changed || acc.sn != "X" {
		t.Fatalf("%v %v %s", changed, err, acc.sn)
	}
}

func TestContextCancelsAPICall(t *testing.T) {
	f := newFakeMega(t)
	c, _ := f.login(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Quota(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
