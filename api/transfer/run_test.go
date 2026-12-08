package transfer_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"app/transfer"
)

type scene struct {
	manager *transfer.Manager
	a       *fakeAccount
	b       *fakeAccount
}

func newScene() scene {
	manager := transfer.NewManager()
	a, b := newAccount("a"), newAccount("b")
	manager.UseAccounts(fakeAccounts{items: map[string]*fakeAccount{"a": a, "b": b}})

	return scene{manager: manager, a: a, b: b}
}

func (s scene) wait(t *testing.T, id string) transfer.Job {
	t.Helper()

	s.manager.Wait()

	for _, job := range s.manager.List() {
		if job.ID == id {
			return job
		}
	}

	t.Fatalf("job %s not found", id)

	return transfer.Job{}
}

func tree(s scene) (folder string) {
	folder = s.a.addFolder(s.a.root, "Proyek")
	inner := s.a.addFolder(folder, "Dalam")
	s.a.addFolder(folder, "Kosong")
	s.a.addFile(folder, "satu.txt", []byte("12345"))
	s.a.addFile(inner, "dua.txt", []byte("abcdefgh"))

	return folder
}

func TestSameAccountMoveAndCopy(t *testing.T) {
	s := newScene()
	file := s.a.addFile(s.a.root, "f.txt", []byte("x"))
	dest := s.a.addFolder(s.a.root, "Tujuan")

	id, done, err := s.manager.Run(context.Background(), "move", []transfer.NodeRef{{AccountID: "a", NodeID: file}}, transfer.Target{AccountID: "a", FolderID: &dest})
	if err != nil || id != "" || !done {
		t.Fatalf("move = %q %v %v", id, done, err)
	}

	if got := s.a.childrenNamed(dest); !reflect.DeepEqual(got, []string{"f.txt"}) {
		t.Fatalf("dest = %v", got)
	}

	id, done, err = s.manager.Run(context.Background(), "copy", []transfer.NodeRef{{AccountID: "a", NodeID: file}}, transfer.Target{AccountID: "a"})
	if err != nil || id != "" || !done {
		t.Fatalf("copy = %q %v %v", id, done, err)
	}

	if got := s.a.childrenNamed(s.a.root); !reflect.DeepEqual(got, []string{"Tujuan", "f.txt"}) {
		t.Fatalf("root = %v", got)
	}

	if len(s.manager.List()) != 0 {
		t.Fatal("same account must not create a job")
	}
}

func TestCrossAccountCopyRecursive(t *testing.T) {
	s := newScene()
	folder := tree(s)

	id, done, err := s.manager.Run(context.Background(), "copy", []transfer.NodeRef{{AccountID: "a", NodeID: folder}}, transfer.Target{AccountID: "b"})
	if err != nil || id == "" || done {
		t.Fatalf("run = %q %v %v", id, done, err)
	}

	job := s.wait(t, id)
	if job.Status != "done" || job.BytesTotal != 13 || job.BytesDone != 13 || job.ItemsTotal != 3 || job.ItemsDone != 3 {
		t.Fatalf("job = %+v", job)
	}

	if job.SourceAccountLabel == nil || *job.SourceAccountLabel != "Akun a" || job.TargetAccountLabel == nil || *job.TargetAccountLabel != "Akun b" {
		t.Fatalf("labels = %v %v", job.SourceAccountLabel, job.TargetAccountLabel)
	}

	proyek, ok := s.b.find(s.b.root, "Proyek")
	if !ok {
		t.Fatal("folder missing in target")
	}

	if got := s.b.childrenNamed(proyek.Handle); !reflect.DeepEqual(got, []string{"Dalam", "Kosong", "satu.txt"}) {
		t.Fatalf("children = %v", got)
	}

	dalam, _ := s.b.find(proyek.Handle, "Dalam")
	if got := s.b.childrenNamed(dalam.Handle); !reflect.DeepEqual(got, []string{"dua.txt"}) {
		t.Fatalf("inner = %v", got)
	}

	file, _ := s.b.find(dalam.Handle, "dua.txt")
	if string(s.b.content[file.Handle]) != "abcdefgh" {
		t.Fatal("content mismatch")
	}

	if _, ok := s.a.Entry(folder); !ok || s.a.entries[folder].ParentHandle != s.a.root {
		t.Fatal("copy must keep source")
	}
}

func TestCrossAccountMoveTrashesSource(t *testing.T) {
	s := newScene()
	folder := tree(s)

	id, _, err := s.manager.Run(context.Background(), "move", []transfer.NodeRef{{AccountID: "a", NodeID: folder}}, transfer.Target{AccountID: "b"})
	if err != nil {
		t.Fatal(err)
	}

	if job := s.wait(t, id); job.Status != "done" {
		t.Fatalf("job = %+v", job)
	}

	if s.a.entries[folder].ParentHandle != s.a.trash {
		t.Fatal("source folder not trashed")
	}

	for _, entry := range s.a.entries {
		if entry.Kind == 0 && entry.ParentHandle != s.a.trash && entry.Name != "" {
			if entry.Name == "satu.txt" || entry.Name == "dua.txt" {
				t.Fatalf("file %s still live", entry.Name)
			}
		}
	}
}

func TestMoveFailureKeepsSource(t *testing.T) {
	s := newScene()
	folder := s.a.addFolder(s.a.root, "Proyek")
	s.a.addFile(folder, "a-bagus.txt", []byte("ok"))
	s.a.addFile(folder, "rusak.txt", []byte("bad"))
	s.a.failName = "rusak.txt"

	id, _, err := s.manager.Run(context.Background(), "move", []transfer.NodeRef{{AccountID: "a", NodeID: folder}}, transfer.Target{AccountID: "b"})
	if err != nil {
		t.Fatal(err)
	}

	job := s.wait(t, id)
	if job.Status != "error" || job.Message == nil {
		t.Fatalf("job = %+v", job)
	}

	if s.a.entries[folder].ParentHandle != s.a.root {
		t.Fatal("folder source removed after failure")
	}

	bad, _ := s.a.find(folder, "rusak.txt")
	if bad.ParentHandle != folder {
		t.Fatal("failed file removed")
	}
}

func TestCancelMidTransfer(t *testing.T) {
	s := newScene()
	s.a.gate = make(chan struct{})
	s.a.started = make(chan struct{}, 1)
	s.b.failImport = true

	file := s.a.addFile(s.a.root, "besar.bin", []byte("0123456789"))

	id, _, err := s.manager.Run(context.Background(), "move", []transfer.NodeRef{{AccountID: "a", NodeID: file}}, transfer.Target{AccountID: "b"})
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-s.a.started:
	case <-time.After(5 * time.Second):
		t.Fatal("transfer did not start")
	}

	if !s.manager.Cancel(id) {
		t.Fatal("cancel failed")
	}

	job := s.wait(t, id)
	if job.Status != "cancelled" {
		t.Fatalf("job = %+v", job)
	}

	if s.a.entries[file].ParentHandle != s.a.root {
		t.Fatal("source removed after cancel")
	}

	if _, ok := s.b.find(s.b.root, "besar.bin"); ok {
		t.Fatal("partial file committed")
	}
}

func TestInsufficientQuota(t *testing.T) {
	s := newScene()
	s.b.quota.SpaceTotal = 10
	s.b.quota.SpaceUsed = 5
	file := s.a.addFile(s.a.root, "besar.bin", []byte("0123456789"))

	id, done, err := s.manager.Run(context.Background(), "copy", []transfer.NodeRef{{AccountID: "a", NodeID: file}}, transfer.Target{AccountID: "b"})
	if err != nil || id == "" || done {
		t.Fatalf("run = %q %v %v", id, done, err)
	}

	job := s.wait(t, id)
	if job.Status != "error" || job.Message == nil || *job.Message != "Kuota akun tujuan tidak cukup untuk menampung berkas ini" {
		t.Fatalf("job = %+v", job)
	}

	if len(s.b.uploads) != 0 {
		t.Fatal("upload started despite quota")
	}
}

func TestFolderIntoItself(t *testing.T) {
	s := newScene()
	folder := tree(s)
	inner, _ := s.a.find(folder, "Dalam")

	for _, target := range []string{folder, inner.Handle} {
		target := target

		_, _, err := s.manager.Run(context.Background(), "move", []transfer.NodeRef{{AccountID: "a", NodeID: folder}}, transfer.Target{AccountID: "a", FolderID: &target})
		if err == nil {
			t.Fatalf("target %s accepted", target)
		}

		var failure *transfer.Failure
		if !asFailure(err, &failure) || !failure.Invalid {
			t.Fatalf("err = %v", err)
		}
	}

	if s.a.entries[folder].ParentHandle != s.a.root {
		t.Fatal("folder moved")
	}
}

func TestInvalidInput(t *testing.T) {
	s := newScene()
	file := s.a.addFile(s.a.root, "f", nil)

	cases := []struct {
		name      string
		operation string
		items     []transfer.NodeRef
		target    transfer.Target
	}{
		{"operation", "rename", []transfer.NodeRef{{AccountID: "a", NodeID: file}}, transfer.Target{AccountID: "b"}},
		{"empty", "move", nil, transfer.Target{AccountID: "b"}},
		{"target account", "move", []transfer.NodeRef{{AccountID: "a", NodeID: file}}, transfer.Target{AccountID: "zzz"}},
		{"missing node", "move", []transfer.NodeRef{{AccountID: "a", NodeID: "nope"}}, transfer.Target{AccountID: "b"}},
	}

	for _, tc := range cases {
		if _, _, err := s.manager.Run(context.Background(), tc.operation, tc.items, tc.target); err == nil {
			t.Errorf("%s: no error", tc.name)
		}
	}
}

func asFailure(err error, target **transfer.Failure) bool {
	return errors.As(err, target)
}

func TestCrossAccountUsesImportAndRevokesLinks(t *testing.T) {
	s := newScene()
	folder := tree(s)

	id, _, err := s.manager.Run(context.Background(), "copy", []transfer.NodeRef{{AccountID: "a", NodeID: folder}}, transfer.Target{AccountID: "b"})
	if err != nil {
		t.Fatal(err)
	}

	job := s.wait(t, id)
	if job.Status != "done" || job.BytesDone != 13 || job.ItemsDone != 3 {
		t.Fatalf("job = %+v", job)
	}

	if len(s.b.uploads) != 0 || s.a.exports != 2 || s.b.imports != 2 {
		t.Fatalf("uploads=%v exports=%d imports=%d", s.b.uploads, s.a.exports, s.b.imports)
	}

	if s.a.revoked != 2 || len(s.a.shared) != 0 {
		t.Fatalf("revoked=%d shared=%v", s.a.revoked, s.a.shared)
	}
}

func TestImportKeepsPreexistingLink(t *testing.T) {
	s := newScene()
	file := s.a.addFile(s.a.root, "f.txt", []byte("x"))
	s.a.preshared = map[string]bool{file: true}

	id, _, err := s.manager.Run(context.Background(), "copy", []transfer.NodeRef{{AccountID: "a", NodeID: file}}, transfer.Target{AccountID: "b"})
	if err != nil {
		t.Fatal(err)
	}

	if job := s.wait(t, id); job.Status != "done" {
		t.Fatalf("job = %+v", job)
	}

	if s.a.revoked != 0 {
		t.Fatalf("revoked = %d", s.a.revoked)
	}
}

func TestImportFailureFallsBackToStream(t *testing.T) {
	s := newScene()
	folder := tree(s)
	s.b.failImport = true

	id, _, err := s.manager.Run(context.Background(), "move", []transfer.NodeRef{{AccountID: "a", NodeID: folder}}, transfer.Target{AccountID: "b"})
	if err != nil {
		t.Fatal(err)
	}

	job := s.wait(t, id)
	if job.Status != "done" || job.BytesDone != 13 || job.ItemsDone != 3 {
		t.Fatalf("job = %+v", job)
	}

	if len(s.b.uploads) != 2 || s.a.revoked != 2 {
		t.Fatalf("uploads=%v revoked=%d", s.b.uploads, s.a.revoked)
	}

	if s.a.entries[folder].ParentHandle != s.a.trash {
		t.Fatal("source not trashed")
	}
}

func TestExportFailureFallsBackToStream(t *testing.T) {
	s := newScene()
	file := s.a.addFile(s.a.root, "f.txt", []byte("hello"))
	s.a.failExport = true

	id, _, err := s.manager.Run(context.Background(), "copy", []transfer.NodeRef{{AccountID: "a", NodeID: file}}, transfer.Target{AccountID: "b"})
	if err != nil {
		t.Fatal(err)
	}

	job := s.wait(t, id)
	if job.Status != "done" || job.BytesDone != 5 || len(s.b.uploads) != 1 || s.b.imports != 0 {
		t.Fatalf("job=%+v uploads=%v imports=%d", job, s.b.uploads, s.b.imports)
	}
}
