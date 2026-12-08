package pool

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"app/mega"
	"app/vault"
)

const (
	ExpiredMessage = "MEGA session expired, sign in to this account again"
	QuotaTTL       = 30 * time.Second
)

var (
	ErrNotFound = errors.New("pool: account not found")
	ErrExists   = errors.New("pool: account already exists")
	ErrExpired  = errors.New("pool: " + ExpiredMessage)
	ErrMismatch = errors.New("pool: login belongs to a different MEGA account")
)

type Status string

const (
	StatusReady Status = "ready"
	StatusError Status = "error"
)

type Record struct {
	ID        string
	Email     string
	Label     string
	Session   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Store interface {
	Find(ctx context.Context, id string) (Record, bool, error)
	All(ctx context.Context) ([]Record, error)
	Save(ctx context.Context, record Record) error
	Rename(ctx context.Context, id, label string) error
	Delete(ctx context.Context, id string) error
}

type Info struct {
	ID        string
	Email     string
	Label     string
	Status    Status
	Message   string
	Quota     *mega.Quota
	CreatedAt time.Time
}

type Config struct {
	Dialer    mega.Dialer
	Store     Store
	Vault     *vault.Vault
	Now       func() time.Time
	IsExpired func(error) bool
}

type Pool struct {
	dialer    mega.Dialer
	store     Store
	vault     *vault.Vault
	now       func() time.Time
	isExpired func(error) bool

	mu        sync.Mutex
	entries   map[string]*entry
	listeners []func(accountID string)
}

type entry struct {
	mu      sync.Mutex
	client  mega.Client
	failure string
	quota   mega.Quota
	quotaAt time.Time
}

type storedSession struct {
	SID       string `json:"sid"`
	MasterKey []byte `json:"masterKey"`
}

func New(config Config) *Pool {
	pool := &Pool{
		dialer:    config.Dialer,
		store:     config.Store,
		vault:     config.Vault,
		now:       config.Now,
		isExpired: config.IsExpired,
		entries:   map[string]*entry{},
	}

	if pool.now == nil {
		pool.now = time.Now
	}

	if pool.isExpired == nil {
		pool.isExpired = IsExpired
	}

	return pool
}

func IsExpired(err error) bool {
	if err == nil {
		return false
	}

	if errors.Is(err, ErrExpired) {
		return true
	}

	return strings.Contains(err.Error(), "ESID")
}

func (p *Pool) OnTreeChange(listener func(accountID string)) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.listeners = append(p.listeners, listener)
}

func (p *Pool) Get(ctx context.Context, id string) (mega.Client, error) {
	e := p.entry(id)

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.failure != "" {
		return nil, ErrExpired
	}

	if e.client != nil {
		return e.client, nil
	}

	record, found, err := p.store.Find(ctx, id)
	if err != nil {
		return nil, err
	}

	if !found {
		p.forget(id)

		return nil, ErrNotFound
	}

	session, err := p.openSession(record.Session)
	if err != nil {
		return nil, err
	}

	client, err := p.dialer.Restore(ctx, record.Email, session)
	if err != nil {
		if p.isExpired(err) {
			e.failure = ExpiredMessage

			return nil, ErrExpired
		}

		return nil, err
	}

	p.attach(id, e, client)

	return client, nil
}

func (p *Pool) Report(id string, err error) bool {
	if !p.isExpired(err) {
		return false
	}

	e := p.entry(id)

	e.mu.Lock()
	defer e.mu.Unlock()

	e.failure = ExpiredMessage
	p.detach(e)

	return true
}

func (p *Pool) Add(ctx context.Context, email, password, label, secondFactor string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))

	client, session, err := p.dialer.Login(ctx, email, password, secondFactor)
	if err != nil {
		return "", err
	}

	id := client.Handle()

	if _, found, err := p.store.Find(ctx, id); err != nil || found {
		_ = client.Close()

		if err != nil {
			return "", err
		}

		return "", ErrExists
	}

	sealed, err := p.sealSession(session)
	if err != nil {
		_ = client.Close()

		return "", err
	}

	label = strings.TrimSpace(label)
	if label == "" {
		label = email
	}

	if err := p.store.Save(ctx, Record{ID: id, Email: email, Label: label, Session: sealed}); err != nil {
		_ = client.Close()

		return "", err
	}

	p.install(id, client)

	return id, nil
}

func (p *Pool) Relogin(ctx context.Context, id, password, secondFactor string) error {
	record, found, err := p.store.Find(ctx, id)
	if err != nil {
		return err
	}

	if !found {
		return ErrNotFound
	}

	client, session, err := p.dialer.Login(ctx, record.Email, password, secondFactor)
	if err != nil {
		return err
	}

	if client.Handle() != id {
		_ = client.Close()

		return ErrMismatch
	}

	record.Session, err = p.sealSession(session)
	if err != nil {
		_ = client.Close()

		return err
	}

	if err := p.store.Save(ctx, record); err != nil {
		_ = client.Close()

		return err
	}

	p.install(id, client)

	return nil
}

func (p *Pool) Rename(ctx context.Context, id, label string) error {
	return p.store.Rename(ctx, id, strings.TrimSpace(label))
}

func (p *Pool) Remove(ctx context.Context, id string) error {
	if err := p.store.Delete(ctx, id); err != nil {
		return err
	}

	e := p.entry(id)

	e.mu.Lock()
	p.detach(e)
	e.mu.Unlock()

	p.forget(id)

	return nil
}

func (p *Pool) Quota(ctx context.Context, id string) (mega.Quota, error) {
	client, err := p.Get(ctx, id)
	if err != nil {
		return mega.Quota{}, err
	}

	e := p.entry(id)

	e.mu.Lock()
	if !e.quotaAt.IsZero() && p.now().Sub(e.quotaAt) < QuotaTTL {
		quota := e.quota
		e.mu.Unlock()

		return quota, nil
	}
	e.mu.Unlock()

	quota, err := client.Quota(ctx)
	if err != nil {
		p.Report(id, err)

		return mega.Quota{}, err
	}

	e.mu.Lock()
	e.quota = quota
	e.quotaAt = p.now()
	e.mu.Unlock()

	return quota, nil
}

func (p *Pool) InvalidateQuota(id string) {
	e := p.entry(id)

	e.mu.Lock()
	e.quotaAt = time.Time{}
	e.mu.Unlock()
}

func (p *Pool) List(ctx context.Context) ([]Info, error) {
	records, err := p.store.All(ctx)
	if err != nil {
		return nil, err
	}

	infos := make([]Info, len(records))

	var group sync.WaitGroup
	for index, record := range records {
		group.Add(1)

		go func() {
			defer group.Done()

			infos[index] = p.describe(ctx, record)
		}()
	}

	group.Wait()

	return infos, nil
}

func (p *Pool) Close() {
	p.mu.Lock()
	entries := slices.Collect(mapValues(p.entries))
	p.entries = map[string]*entry{}
	p.mu.Unlock()

	for _, e := range entries {
		e.mu.Lock()
		p.detach(e)
		e.mu.Unlock()
	}
}

func (p *Pool) describe(ctx context.Context, record Record) Info {
	info := Info{
		ID:        record.ID,
		Email:     record.Email,
		Label:     record.Label,
		Status:    StatusReady,
		CreatedAt: record.CreatedAt,
	}

	quota, err := p.Quota(ctx, record.ID)
	switch {
	case err == nil:
		info.Quota = &quota
	case errors.Is(err, ErrExpired):
		info.Status = StatusError
		info.Message = ExpiredMessage
	default:
		info.Status = StatusError
		info.Message = "Failed to reach MEGA for this account"
	}

	return info
}

func (p *Pool) install(id string, client mega.Client) {
	e := p.entry(id)

	e.mu.Lock()
	defer e.mu.Unlock()

	p.detach(e)

	e.failure = ""
	e.quotaAt = time.Time{}

	p.attach(id, e, client)
}

func (p *Pool) attach(id string, e *entry, client mega.Client) {
	client.OnChange(func() {
		p.emit(id)
	})

	e.client = client
}

func (p *Pool) detach(e *entry) {
	if e.client != nil {
		_ = e.client.Close()
		e.client = nil
	}
}

func (p *Pool) emit(id string) {
	p.mu.Lock()
	listeners := slices.Clone(p.listeners)
	p.mu.Unlock()

	for _, listener := range listeners {
		listener(id)
	}
}

func (p *Pool) entry(id string) *entry {
	p.mu.Lock()
	defer p.mu.Unlock()

	e, ok := p.entries[id]
	if !ok {
		e = &entry{}
		p.entries[id] = e
	}

	return e
}

func (p *Pool) forget(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	delete(p.entries, id)
}

func (p *Pool) sealSession(session mega.Session) (string, error) {
	raw, err := json.Marshal(storedSession{SID: session.SessionID, MasterKey: session.MasterKey})
	if err != nil {
		return "", err
	}

	return p.vault.Encrypt(raw)
}

func (p *Pool) openSession(sealed string) (mega.Session, error) {
	raw, err := p.vault.Decrypt(sealed)
	if err != nil {
		return mega.Session{}, err
	}

	var stored storedSession
	if err := json.Unmarshal(raw, &stored); err != nil {
		return mega.Session{}, err
	}

	return mega.Session{SessionID: stored.SID, MasterKey: stored.MasterKey}, nil
}

func mapValues[K comparable, V any](items map[K]V) func(yield func(V) bool) {
	return func(yield func(V) bool) {
		for _, value := range items {
			if !yield(value) {
				return
			}
		}
	}
}
