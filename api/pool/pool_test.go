package pool_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"app/mega"
	"app/pool"
	"app/vault"
)

type fakeClient struct {
	mega.Client
	handle     string
	email      string
	quotaCalls atomic.Int32
	quotaErr   error
	closed     atomic.Bool
	listener   func()
	used       uint64
}

func (c *fakeClient) Handle() string { return c.handle }
func (c *fakeClient) Email() string  { return c.email }
func (c *fakeClient) Close() error   { c.closed.Store(true); return nil }
func (c *fakeClient) OnChange(listener func()) {
	c.listener = listener
}

func (c *fakeClient) Quota(context.Context) (mega.Quota, error) {
	c.quotaCalls.Add(1)

	if c.quotaErr != nil {
		return mega.Quota{}, c.quotaErr
	}

	return mega.Quota{Plan: "Free", SpaceUsed: c.used, SpaceTotal: 20 << 30}, nil
}

type fakeDialer struct {
	mu          sync.Mutex
	handles     map[string]string
	logins      int
	restores    atomic.Int32
	restoreErr  error
	restoreWait chan struct{}
	clients     []*fakeClient
	lastSession mega.Session
}

func (d *fakeDialer) Login(_ context.Context, email, password, secondFactor string) (mega.Client, mega.Session, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if password != "benar" {
		return nil, mega.Session{}, errors.New("wrong password")
	}

	d.logins++

	client := &fakeClient{handle: d.handles[email], email: email}
	d.clients = append(d.clients, client)

	return client, mega.Session{SessionID: "sid-" + email, MasterKey: []byte("kunci-" + email)}, nil
}

func (d *fakeDialer) Restore(_ context.Context, email string, session mega.Session) (mega.Client, error) {
	d.restores.Add(1)

	if d.restoreWait != nil {
		<-d.restoreWait
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	d.lastSession = session

	if d.restoreErr != nil {
		return nil, d.restoreErr
	}

	client := &fakeClient{handle: d.handles[email], email: email}
	d.clients = append(d.clients, client)

	return client, nil
}

type memoryStore struct {
	mu      sync.Mutex
	records map[string]pool.Record
	order   []string
}

func newStore() *memoryStore {
	return &memoryStore{records: map[string]pool.Record{}}
}

func (s *memoryStore) Find(_ context.Context, id string) (pool.Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.records[id]

	return record, ok, nil
}

func (s *memoryStore) All(context.Context) ([]pool.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var all []pool.Record
	for _, id := range s.order {
		all = append(all, s.records[id])
	}

	return all, nil
}

func (s *memoryStore) Save(_ context.Context, record pool.Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.records[record.ID]; !ok {
		s.order = append(s.order, record.ID)
	}

	s.records[record.ID] = record

	return nil
}

func (s *memoryStore) Rename(_ context.Context, id, label string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.records[id]
	if !ok {
		return pool.ErrNotFound
	}

	record.Label = label
	s.records[id] = record

	return nil
}

func (s *memoryStore) Delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.records, id)

	for index, existing := range s.order {
		if existing == id {
			s.order = append(s.order[:index], s.order[index+1:]...)
			break
		}
	}

	return nil
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
}

type fixture struct {
	pool   *pool.Pool
	dialer *fakeDialer
	store  *memoryStore
	vault  *vault.Vault
	clock  *clock
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	keeper, err := vault.FromBase64(vault.GenerateKey())
	if err != nil {
		t.Fatal(err)
	}

	f := &fixture{
		dialer: &fakeDialer{handles: map[string]string{"a@x.test": "HANDLE-A", "b@x.test": "HANDLE-B"}},
		store:  newStore(),
		vault:  keeper,
		clock:  &clock{now: time.Unix(1_700_000_000, 0)},
	}

	f.pool = pool.New(pool.Config{Dialer: f.dialer, Store: f.store, Vault: keeper, Now: f.clock.Now})
	t.Cleanup(f.pool.Close)

	return f
}

func (f *fixture) add(t *testing.T, email string) string {
	t.Helper()

	id, err := f.pool.Add(context.Background(), email, "benar", "Label "+email, "")
	if err != nil {
		t.Fatal(err)
	}

	return id
}

func (f *fixture) restart() {
	f.pool = pool.New(pool.Config{Dialer: f.dialer, Store: f.store, Vault: f.vault, Now: f.clock.Now})
}

func TestAddStoresAnEncryptedSessionAndKeepsTheClient(t *testing.T) {
	f := newFixture(t)

	id := f.add(t, "A@x.test")
	if id != "HANDLE-A" {
		t.Fatalf("id = %q, want the MEGA handle", id)
	}

	record, _, _ := f.store.Find(context.Background(), id)
	if record.Email != "a@x.test" || record.Label != "Label A@x.test" {
		t.Fatalf("record = %+v", record)
	}

	if record.Session == "" || record.Session == "sid-a@x.test" {
		t.Fatal("the session must be stored encrypted")
	}

	plain, err := f.vault.Decrypt(record.Session)
	if err != nil || !contains(plain, "sid-a@x.test") {
		t.Fatalf("stored session does not decrypt to the dialer session: %v", err)
	}

	if _, err := f.pool.Get(context.Background(), id); err != nil {
		t.Fatal(err)
	}

	if f.dialer.restores.Load() != 0 {
		t.Fatal("a freshly added account must not be restored again")
	}
}

func contains(haystack []byte, needle string) bool {
	return len(needle) > 0 && string(haystack) != "" && indexOf(string(haystack), needle) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}

	return -1
}

func TestAddRejectsDuplicatesAndBadLogins(t *testing.T) {
	f := newFixture(t)
	f.add(t, "a@x.test")

	if _, err := f.pool.Add(context.Background(), "a@x.test", "benar", "dua", ""); !errors.Is(err, pool.ErrExists) {
		t.Fatalf("duplicate: err = %v, want ErrExists", err)
	}

	if !f.dialer.clients[len(f.dialer.clients)-1].closed.Load() {
		t.Fatal("the duplicate login's client must be closed")
	}

	if _, err := f.pool.Add(context.Background(), "b@x.test", "salah", "", ""); err == nil {
		t.Fatal("a bad password must fail")
	}

	if records, _ := f.store.All(context.Background()); len(records) != 1 {
		t.Fatalf("%d records stored, want 1", len(records))
	}
}

func TestGetRestoresLazilyAndOnlyOnce(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, "a@x.test")
	f.restart()

	if f.dialer.restores.Load() != 0 {
		t.Fatal("nothing may be restored before the first Get")
	}

	first, err := f.pool.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}

	second, err := f.pool.Get(context.Background(), id)
	if err != nil || first != second {
		t.Fatalf("second Get must return the cached client: %v", err)
	}

	if f.dialer.restores.Load() != 1 {
		t.Fatalf("restores = %d, want 1", f.dialer.restores.Load())
	}

	if f.dialer.lastSession.SessionID != "sid-a@x.test" || string(f.dialer.lastSession.MasterKey) != "kunci-a@x.test" {
		t.Fatalf("restore got session %+v", f.dialer.lastSession)
	}
}

func TestConcurrentGetsRestoreOnce(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, "a@x.test")
	f.restart()

	f.dialer.restoreWait = make(chan struct{})

	var group sync.WaitGroup
	for range 8 {
		group.Add(1)

		go func() {
			defer group.Done()

			if _, err := f.pool.Get(context.Background(), id); err != nil {
				t.Error(err)
			}
		}()
	}

	time.Sleep(50 * time.Millisecond)
	close(f.dialer.restoreWait)
	group.Wait()

	if f.dialer.restores.Load() != 1 {
		t.Fatalf("restores = %d, want 1", f.dialer.restores.Load())
	}
}

func TestGetUnknownAccount(t *testing.T) {
	f := newFixture(t)

	if _, err := f.pool.Get(context.Background(), "nope"); !errors.Is(err, pool.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestESIDMarksTheAccountAsErroredUntilRelogin(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, "a@x.test")
	f.add(t, "b@x.test")
	f.restart()

	f.dialer.restoreErr = errors.New("API error -15 (ESID)")

	if _, err := f.pool.Get(context.Background(), id); !errors.Is(err, pool.ErrExpired) {
		t.Fatalf("err = %v, want ErrExpired", err)
	}

	f.dialer.restoreErr = nil
	before := f.dialer.restores.Load()

	if _, err := f.pool.Get(context.Background(), id); !errors.Is(err, pool.ErrExpired) {
		t.Fatalf("the failure must stick: err = %v", err)
	}

	if f.dialer.restores.Load() != before {
		t.Fatal("a failed account must not be retried against MEGA on every call")
	}

	infos, err := f.pool.List(context.Background())
	if err != nil || len(infos) != 2 {
		t.Fatalf("List = %v, %v", infos, err)
	}

	if infos[0].Status != pool.StatusError || infos[0].Message != "MEGA session expired, sign in to this account again" || infos[0].Quota != nil {
		t.Fatalf("errored account info = %+v", infos[0])
	}

	if infos[1].Status != pool.StatusReady || infos[1].Quota == nil || infos[1].Quota.SpaceTotal == 0 {
		t.Fatalf("healthy account info = %+v", infos[1])
	}

	if err := f.pool.Relogin(context.Background(), id, "benar", "123456"); err != nil {
		t.Fatal(err)
	}

	if _, err := f.pool.Get(context.Background(), id); err != nil {
		t.Fatalf("after relogin: %v", err)
	}

	infos, _ = f.pool.List(context.Background())
	if infos[0].Status != pool.StatusReady {
		t.Fatalf("after relogin status = %s", infos[0].Status)
	}
}

func TestESIDFromALiveClientMarksTheAccount(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, "a@x.test")

	client, _ := f.pool.Get(context.Background(), id)

	if f.pool.Report(id, errors.New("boom")) {
		t.Fatal("a non-ESID error must not mark the account")
	}

	if !f.pool.Report(id, errors.New("API error -15 (ESID)")) {
		t.Fatal("an ESID error must mark the account")
	}

	if !client.(*fakeClient).closed.Load() {
		t.Fatal("the dead client must be closed")
	}

	if _, err := f.pool.Get(context.Background(), id); !errors.Is(err, pool.ErrExpired) {
		t.Fatalf("err = %v, want ErrExpired", err)
	}
}

func TestQuotaFailingWithESIDMarksTheAccount(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, "a@x.test")

	client, _ := f.pool.Get(context.Background(), id)
	client.(*fakeClient).quotaErr = errors.New("ESID")

	if _, err := f.pool.Quota(context.Background(), id); err == nil {
		t.Fatal("expected an error")
	}

	if _, err := f.pool.Get(context.Background(), id); !errors.Is(err, pool.ErrExpired) {
		t.Fatalf("err = %v, want ErrExpired", err)
	}
}

func TestReloginRejectsAnotherMEGAAccount(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, "a@x.test")

	f.dialer.handles["a@x.test"] = "HANDLE-OTHER"

	if err := f.pool.Relogin(context.Background(), id, "benar", ""); !errors.Is(err, pool.ErrMismatch) {
		t.Fatalf("err = %v, want ErrMismatch", err)
	}

	if err := f.pool.Relogin(context.Background(), "nope", "benar", ""); !errors.Is(err, pool.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestQuotaIsCachedForThirtySeconds(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, "a@x.test")

	client, _ := f.pool.Get(context.Background(), id)
	fake := client.(*fakeClient)

	for range 3 {
		if _, err := f.pool.Quota(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}

	if fake.quotaCalls.Load() != 1 {
		t.Fatalf("quota calls = %d, want 1", fake.quotaCalls.Load())
	}

	f.clock.Advance(29 * time.Second)
	f.pool.Quota(context.Background(), id)

	if fake.quotaCalls.Load() != 1 {
		t.Fatal("still inside the 30 second window")
	}

	f.clock.Advance(2 * time.Second)
	f.pool.Quota(context.Background(), id)

	if fake.quotaCalls.Load() != 2 {
		t.Fatalf("quota calls = %d, want 2 after expiry", fake.quotaCalls.Load())
	}

	f.pool.InvalidateQuota(id)
	f.pool.Quota(context.Background(), id)

	if fake.quotaCalls.Load() != 3 {
		t.Fatalf("quota calls = %d, want 3 after invalidation", fake.quotaCalls.Load())
	}
}

func TestOnTreeChangeForwardsClientEvents(t *testing.T) {
	f := newFixture(t)

	var mu sync.Mutex
	var seen []string

	f.pool.OnTreeChange(func(accountID string) {
		mu.Lock()
		defer mu.Unlock()

		seen = append(seen, accountID)
	})

	a := f.add(t, "a@x.test")
	b := f.add(t, "b@x.test")

	clientA, _ := f.pool.Get(context.Background(), a)
	clientB, _ := f.pool.Get(context.Background(), b)

	clientB.(*fakeClient).listener()
	clientA.(*fakeClient).listener()
	clientA.(*fakeClient).listener()

	mu.Lock()
	defer mu.Unlock()

	want := []string{"HANDLE-B", "HANDLE-A", "HANDLE-A"}
	if len(seen) != len(want) {
		t.Fatalf("seen = %v, want %v", seen, want)
	}

	for index := range want {
		if seen[index] != want[index] {
			t.Fatalf("seen = %v, want %v", seen, want)
		}
	}
}

func TestRemoveClosesAndForgetsTheAccount(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, "a@x.test")

	client, _ := f.pool.Get(context.Background(), id)

	if err := f.pool.Remove(context.Background(), id); err != nil {
		t.Fatal(err)
	}

	if !client.(*fakeClient).closed.Load() {
		t.Fatal("the client must be closed")
	}

	if _, err := f.pool.Get(context.Background(), id); !errors.Is(err, pool.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}

	if infos, _ := f.pool.List(context.Background()); len(infos) != 0 {
		t.Fatalf("List = %v, want empty", infos)
	}
}

func TestRenameChangesTheLabel(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, "a@x.test")

	if err := f.pool.Rename(context.Background(), id, "  Kantor  "); err != nil {
		t.Fatal(err)
	}

	infos, _ := f.pool.List(context.Background())
	if infos[0].Label != "Kantor" {
		t.Fatalf("label = %q", infos[0].Label)
	}

	if err := f.pool.Rename(context.Background(), "nope", "x"); !errors.Is(err, pool.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestListReportsTransientFailuresWithoutPoisoningTheAccount(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, "a@x.test")
	f.restart()

	f.dialer.restoreErr = errors.New("koneksi putus")

	infos, _ := f.pool.List(context.Background())
	if infos[0].Status != pool.StatusError || infos[0].Message == pool.ExpiredMessage {
		t.Fatalf("info = %+v", infos[0])
	}

	f.dialer.restoreErr = nil

	if _, err := f.pool.Get(context.Background(), id); err != nil {
		t.Fatalf("a transient error must be retried: %v", err)
	}
}
