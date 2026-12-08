package transfer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"sync"
	"time"

	"app/mega"
	"app/pool"
)

const (
	StatusRunning   = "running"
	StatusDone      = "done"
	StatusError     = "error"
	StatusCancelled = "cancelled"

	MaxJobs          = 100
	subscriberBuffer = 64
	progressInterval = 150 * time.Millisecond
)

type NodeRef struct {
	AccountID string `json:"accountId"`
	NodeID    string `json:"nodeId"`
}

type Target struct {
	AccountID string  `json:"accountId"`
	FolderID  *string `json:"folderId"`
}

type Job struct {
	ID                 string  `json:"id"`
	Operation          string  `json:"operation"`
	Title              string  `json:"title"`
	Status             string  `json:"status"`
	BytesDone          int64   `json:"bytesDone"`
	BytesTotal         int64   `json:"bytesTotal"`
	ItemsDone          int     `json:"itemsDone"`
	ItemsTotal         int     `json:"itemsTotal"`
	SourceAccountLabel *string `json:"sourceAccountLabel"`
	TargetAccountLabel *string `json:"targetAccountLabel"`
	Message            *string `json:"message"`
	StartedAt          int64   `json:"startedAt"`
	FinishedAt         *int64  `json:"finishedAt"`
}

type Spec struct {
	Operation   string
	Title       string
	BytesTotal  int64
	ItemsTotal  int
	SourceLabel string
	TargetLabel string
}

type Accounts interface {
	Get(ctx context.Context, id string) (mega.Client, error)
	Quota(ctx context.Context, id string) (mega.Quota, error)
	Report(id string, err error) bool
	List(ctx context.Context) ([]pool.Info, error)
}

type Handle struct {
	manager *Manager
	id      string
	ctx     context.Context
	cancel  context.CancelFunc
	base    context.Context
	last    time.Time
}

type Manager struct {
	mu          sync.Mutex
	jobs        map[string]*Job
	order       []string
	handles     map[string]*Handle
	cancels     map[string]context.CancelFunc
	subscribers map[chan Job]struct{}
	treeWatch   map[chan string]struct{}
	sequence    int64
	accounts    Accounts
	dbctx       context.Context
	restored    bool
	running     sync.WaitGroup
}

func NewManager() *Manager {
	return &Manager{
		jobs:        map[string]*Job{},
		handles:     map[string]*Handle{},
		cancels:     map[string]context.CancelFunc{},
		subscribers: map[chan Job]struct{}{},
		treeWatch:   map[chan string]struct{}{},
	}
}

func (m *Manager) Now() int64 {
	return time.Now().Unix()
}

func (m *Manager) UseAccounts(accounts Accounts) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.accounts = accounts
}

func newID() string {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return time.Now().Format("20060102150405.000000000")
	}

	return "job-" + hex.EncodeToString(raw)
}

func optional(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

func (m *Manager) Start(parent context.Context, spec Spec) *Handle {
	if parent == nil {
		parent = context.Background()
	}

	ctx, cancel := context.WithCancel(parent)
	id := newID()

	handle := &Handle{manager: m, id: id, ctx: ctx, cancel: cancel, base: context.WithoutCancel(parent)}

	job := &Job{
		ID:                 id,
		Operation:          spec.Operation,
		Title:              spec.Title,
		Status:             StatusRunning,
		BytesTotal:         spec.BytesTotal,
		ItemsTotal:         spec.ItemsTotal,
		SourceAccountLabel: optional(spec.SourceLabel),
		TargetAccountLabel: optional(spec.TargetLabel),
		StartedAt:          m.Now(),
	}

	m.mu.Lock()
	m.sequence++
	m.jobs[id] = job
	m.order = append([]string{id}, m.order...)
	m.handles[id] = handle
	m.cancels[id] = cancel
	m.trimLocked()
	m.broadcastLocked(*job)
	m.mu.Unlock()

	return handle
}

func (m *Manager) trimLocked() {
	if len(m.order) <= MaxJobs {
		return
	}

	kept := make([]string, 0, MaxJobs)
	extra := len(m.order) - MaxJobs

	for index := len(m.order) - 1; index >= 0; index-- {
		id := m.order[index]
		if extra > 0 && m.jobs[id].Status != StatusRunning {
			delete(m.jobs, id)
			extra--

			continue
		}

		kept = append(kept, id)
	}

	for left, right := 0, len(kept)-1; left < right; left, right = left+1, right-1 {
		kept[left], kept[right] = kept[right], kept[left]
	}

	m.order = kept
}

func (m *Manager) broadcastLocked(job Job) {
	for subscriber := range m.subscribers {
		select {
		case subscriber <- job:
		default:
		}
	}
}

func (h *Handle) Context() context.Context {
	return h.ctx
}

func (h *Handle) ID() string {
	return h.id
}

func (h *Handle) AddBytes(n int64) {
	if n <= 0 {
		return
	}

	m := h.manager
	m.mu.Lock()
	defer m.mu.Unlock()

	job, ok := m.jobs[h.id]
	if !ok || job.Status != StatusRunning {
		return
	}

	job.BytesDone += n

	if now := time.Now(); now.Sub(h.last) >= progressInterval {
		h.last = now
		m.broadcastLocked(*job)
	}
}

func (h *Handle) SetBytes(n int64) {
	h.change(func(job *Job) {
		if n > job.BytesDone {
			job.BytesDone = n
		}
	})
}

func (h *Handle) SetTotals(bytes int64, items int) {
	h.change(func(job *Job) {
		job.BytesTotal = bytes
		job.ItemsTotal = items
	})
}

func (h *Handle) ItemDone() {
	h.change(func(job *Job) {
		job.ItemsDone++
	})
}

func (h *Handle) change(apply func(job *Job)) {
	m := h.manager
	m.mu.Lock()
	defer m.mu.Unlock()

	job, ok := m.jobs[h.id]
	if !ok || job.Status != StatusRunning {
		return
	}

	apply(job)
	m.broadcastLocked(*job)
}

func (h *Handle) Finish(err error) {
	h.manager.finish(h.id, err)
}

func (m *Manager) finish(id string, err error) {
	status, message := outcome(err)

	m.mu.Lock()
	job, ok := m.jobs[id]
	if !ok || job.Status != StatusRunning {
		m.mu.Unlock()

		return
	}

	finished := m.Now()
	job.Status = status
	job.Message = message
	job.FinishedAt = &finished

	if status == StatusDone && job.BytesTotal > job.BytesDone {
		job.BytesDone = job.BytesTotal
	}

	snapshot := *job
	handle := m.handles[id]
	cancel := m.cancels[id]
	delete(m.handles, id)
	delete(m.cancels, id)
	m.broadcastLocked(snapshot)
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	if handle != nil {
		m.persist(handle.base, snapshot)
	}
}

func outcome(err error) (string, *string) {
	switch {
	case err == nil:
		return StatusDone, nil
	case errors.Is(err, context.Canceled):
		message := "Dibatalkan"

		return StatusCancelled, &message
	}

	var failure *Failure

	message := "Transfer gagal, coba lagi nanti"

	switch {
	case errors.As(err, &failure):
		message = failure.Message
	case pool.IsExpired(err):
		message = pool.ExpiredMessage
	case errors.Is(err, pool.ErrNotFound):
		message = "Akun tidak ditemukan"
	}

	return StatusError, &message
}

func (m *Manager) List() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()

	jobs := make([]Job, 0, len(m.order))

	for _, id := range m.order {
		if len(jobs) == MaxJobs {
			break
		}

		jobs = append(jobs, *m.jobs[id])
	}

	return jobs
}

func (m *Manager) Cancel(id string) bool {
	m.mu.Lock()
	_, ok := m.jobs[id]
	cancel := m.cancels[id]
	m.mu.Unlock()

	if !ok {
		return false
	}

	if cancel != nil {
		cancel()
		m.finish(id, context.Canceled)
	}

	return true
}

func (m *Manager) Clear() {
	m.mu.Lock()

	kept := make([]string, 0, len(m.order))

	for _, id := range m.order {
		if m.jobs[id].Status == StatusRunning {
			kept = append(kept, id)

			continue
		}

		delete(m.jobs, id)
	}

	m.order = kept
	ctx := m.dbctx
	m.mu.Unlock()

	m.purge(ctx)
}

func (m *Manager) Subscribe() (<-chan Job, func()) {
	channel := make(chan Job, subscriberBuffer)

	m.mu.Lock()
	m.subscribers[channel] = struct{}{}
	m.mu.Unlock()

	var once sync.Once

	return channel, func() {
		once.Do(func() {
			m.mu.Lock()
			delete(m.subscribers, channel)
			m.mu.Unlock()
		})
	}
}

func (m *Manager) SubscribeTree() (<-chan string, func()) {
	channel := make(chan string, subscriberBuffer)

	m.mu.Lock()
	m.treeWatch[channel] = struct{}{}
	m.mu.Unlock()

	var once sync.Once

	return channel, func() {
		once.Do(func() {
			m.mu.Lock()
			delete(m.treeWatch, channel)
			m.mu.Unlock()
		})
	}
}

func (m *Manager) PublishTree(accountID string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for watcher := range m.treeWatch {
		select {
		case watcher <- accountID:
		default:
		}
	}
}

func (m *Manager) Wait() {
	m.running.Wait()
}

func (m *Manager) Watchers() int {
	m.mu.Lock()
	defer m.mu.Unlock()

	return len(m.subscribers) + len(m.treeWatch)
}

func (m *Manager) sortLocked() {
	sort.SliceStable(m.order, func(a, b int) bool {
		return m.jobs[m.order[a]].StartedAt > m.jobs[m.order[b]].StartedAt
	})
}
