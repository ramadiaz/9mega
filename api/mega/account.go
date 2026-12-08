package mega

import (
	"context"
	"crypto/cipher"
	"sort"
	"sync"
)

type account struct {
	api    *apiClient
	handle string
	email  string
	master []byte
	block  cipher.Block
	tree   *tree
	sn     string

	opMu sync.Mutex

	lmu       sync.Mutex
	listeners []func()

	cancel    context.CancelFunc
	done      chan struct{}
	closeOnce sync.Once
}

func newAccount(api *apiClient, handle, email string, master []byte, block cipher.Block) *account {
	return &account{
		api:    api,
		handle: handle,
		email:  email,
		master: master,
		block:  block,
		tree:   newTree(handle, block),
	}
}

func (a *account) Handle() string { return a.handle }

func (a *account) Email() string { return a.email }

func (a *account) RootHandle() string {
	a.tree.mu.RLock()
	defer a.tree.mu.RUnlock()
	return a.tree.root
}

func (a *account) TrashHandle() string {
	a.tree.mu.RLock()
	defer a.tree.mu.RUnlock()
	return a.tree.trash
}

var planNames = map[int]string{
	0:   "Free",
	1:   "Pro I",
	2:   "Pro II",
	3:   "Pro III",
	4:   "Pro Lite",
	100: "Business",
	101: "Pro Flexi",
}

func planName(utype int) string {
	if name, ok := planNames[utype]; ok {
		return name
	}
	return "Pro"
}

func (a *account) Quota(ctx context.Context) (Quota, error) {
	var res respQuota
	cmd := cmdQuota{Cmd: "uq", Strg: 1, Xfer: 1, Pro: 1, V: 2}
	if err := a.api.call(ctx, cmd, &res); err != nil {
		return Quota{}, err
	}
	return Quota{
		Plan:           planName(res.Utype),
		SpaceUsed:      res.Cstrg,
		SpaceTotal:     res.Mstrg,
		BandwidthUsed:  res.Caxfer + res.Csxfer,
		BandwidthTotal: res.Mxfer,
	}, nil
}

func (a *account) Entries(ctx context.Context) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a.tree.mu.RLock()
	out := make([]Entry, 0, len(a.tree.nodes))
	for _, n := range a.tree.nodes {
		out = append(out, a.tree.entryLocked(n))
	}
	a.tree.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Handle < out[j].Handle })
	return out, nil
}

func (a *account) Entry(handle string) (Entry, bool) {
	a.tree.mu.RLock()
	defer a.tree.mu.RUnlock()
	n, ok := a.tree.nodes[handle]
	if !ok {
		return Entry{}, false
	}
	return a.tree.entryLocked(n), true
}

func (a *account) OnChange(listener func()) {
	if listener == nil {
		return
	}
	a.lmu.Lock()
	a.listeners = append(a.listeners, listener)
	a.lmu.Unlock()
}

func (a *account) notify() {
	a.lmu.Lock()
	ls := append([]func(){}, a.listeners...)
	a.lmu.Unlock()
	for _, l := range ls {
		l()
	}
}

func (a *account) Close() error {
	a.closeOnce.Do(func() {
		if a.cancel != nil {
			a.cancel()
		}
		if a.done != nil {
			<-a.done
		}
	})
	return nil
}

var _ Client = (*account)(nil)
