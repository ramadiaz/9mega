package transfer_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"

	"app/mega"
	"app/pool"
)

type fakeAccount struct {
	mega.Client
	mu       sync.Mutex
	handle   string
	counter  int
	entries  map[string]mega.Entry
	content  map[string][]byte
	trash    string
	root     string
	quota    mega.Quota
	failName string
	gate     chan struct{}
	started  chan struct{}
	uploads  []string

	failExport bool
	failImport bool
	links      map[string]mega.FileLink
	shared     map[string]bool
	exports    int
	imports    int
	revoked    int
	preshared  map[string]bool
}

func newAccount(handle string) *fakeAccount {
	account := &fakeAccount{
		handle:  handle,
		entries: map[string]mega.Entry{},
		content: map[string][]byte{},
		root:    handle + "-root",
		trash:   handle + "-trash",
		quota:   mega.Quota{SpaceTotal: 1 << 30},
	}

	account.entries[account.root] = mega.Entry{Handle: account.root, Kind: mega.KindRoot, Name: "Root"}
	account.entries[account.trash] = mega.Entry{Handle: account.trash, Kind: mega.KindTrash, Name: "Trash"}

	return account
}

func (a *fakeAccount) next() string {
	a.counter++

	return fmt.Sprintf("%s-n%d", a.handle, a.counter)
}

func (a *fakeAccount) addFolder(parent, name string) string {
	a.mu.Lock()
	defer a.mu.Unlock()

	handle := a.next()
	a.entries[handle] = mega.Entry{Handle: handle, ParentHandle: parent, Name: name, Kind: mega.KindFolder}

	return handle
}

func (a *fakeAccount) addFile(parent, name string, data []byte) string {
	a.mu.Lock()
	defer a.mu.Unlock()

	handle := a.next()
	a.entries[handle] = mega.Entry{Handle: handle, ParentHandle: parent, Name: name, Kind: mega.KindFile, Size: int64(len(data))}
	a.content[handle] = data

	return handle
}

func (a *fakeAccount) childrenNamed(parent string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()

	var names []string

	for _, entry := range a.entries {
		if entry.ParentHandle == parent {
			names = append(names, entry.Name)
		}
	}

	sort.Strings(names)

	return names
}

func (a *fakeAccount) find(parent, name string) (mega.Entry, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	for _, entry := range a.entries {
		if entry.ParentHandle == parent && entry.Name == name {
			return entry, true
		}
	}

	return mega.Entry{}, false
}

func (a *fakeAccount) Handle() string      { return a.handle }
func (a *fakeAccount) Email() string       { return a.handle + "@example.com" }
func (a *fakeAccount) RootHandle() string  { return a.root }
func (a *fakeAccount) TrashHandle() string { return a.trash }
func (a *fakeAccount) Close() error        { return nil }
func (a *fakeAccount) OnChange(func())     {}

func (a *fakeAccount) Quota(context.Context) (mega.Quota, error) {
	return a.quota, nil
}

func (a *fakeAccount) Entries(context.Context) ([]mega.Entry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	out := make([]mega.Entry, 0, len(a.entries))
	for _, entry := range a.entries {
		out = append(out, entry)
	}

	return out, nil
}

func (a *fakeAccount) Entry(handle string) (mega.Entry, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	entry, ok := a.entries[handle]

	return entry, ok
}

func (a *fakeAccount) CreateFolder(_ context.Context, parent, name string) (mega.Entry, error) {
	handle := a.addFolder(parent, name)
	entry, _ := a.Entry(handle)

	return entry, nil
}

func (a *fakeAccount) Move(_ context.Context, handle, parent string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	entry, ok := a.entries[handle]
	if !ok {
		return errors.New("not found")
	}

	entry.ParentHandle = parent
	a.entries[handle] = entry

	return nil
}

func (a *fakeAccount) CopyWithin(_ context.Context, handle, parent string) (mega.Entry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	entry, ok := a.entries[handle]
	if !ok {
		return mega.Entry{}, errors.New("not found")
	}

	copied := entry
	copied.Handle = a.next()
	copied.ParentHandle = parent
	a.entries[copied.Handle] = copied
	a.content[copied.Handle] = a.content[handle]

	return copied, nil
}

func (a *fakeAccount) Trash(_ context.Context, handle string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	entry, ok := a.entries[handle]
	if !ok {
		return errors.New("not found")
	}

	entry.ParentHandle = a.trash
	a.entries[handle] = entry

	return nil
}

func (a *fakeAccount) Open(ctx context.Context, handle string, _, _ int64) (io.ReadCloser, error) {
	a.mu.Lock()
	data, ok := a.content[handle]
	entry := a.entries[handle]
	a.mu.Unlock()

	if !ok {
		return nil, errors.New("not found")
	}

	if entry.Name == a.failName {
		return nil, errors.New("boom")
	}

	return io.NopCloser(&gatedReader{ctx: ctx, account: a, reader: bytes.NewReader(data)}), nil
}

type gatedReader struct {
	ctx     context.Context
	account *fakeAccount
	reader  *bytes.Reader
	once    bool
}

func (g *gatedReader) Read(p []byte) (int, error) {
	if g.account.gate != nil && !g.once {
		g.once = true

		select {
		case g.account.started <- struct{}{}:
		default:
		}

		select {
		case <-g.account.gate:
		case <-g.ctx.Done():
			return 0, g.ctx.Err()
		}
	}

	if len(p) > 3 {
		p = p[:3]
	}

	return g.reader.Read(p)
}

func (a *fakeAccount) Upload(ctx context.Context, parent, name string, size int64, body io.Reader, _ func(int64)) (mega.Entry, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return mega.Entry{}, err
	}

	if int64(len(data)) != size {
		return mega.Entry{}, errors.New("size mismatch")
	}

	a.mu.Lock()
	a.uploads = append(a.uploads, name)
	a.mu.Unlock()

	handle := a.addFile(parent, name, data)
	entry, _ := a.Entry(handle)

	return entry, nil
}

func (a *fakeAccount) Export(_ context.Context, handle string) (mega.FileLink, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.failExport {
		return mega.FileLink{}, errors.New("export boom")
	}

	entry, ok := a.entries[handle]
	if !ok || entry.Kind != mega.KindFile {
		return mega.FileLink{}, errors.New("not found")
	}

	if entry.Name == a.failName {
		return mega.FileLink{}, errors.New("export boom")
	}

	a.exports++

	if a.links == nil {
		a.links = map[string]mega.FileLink{}
		a.shared = map[string]bool{}
	}

	created := !a.shared[handle] && !a.preshared[handle]
	a.shared[handle] = true
	link := mega.FileLink{PublicHandle: "ph-" + handle, Key: bytes.Repeat([]byte{1}, 32), Name: entry.Name, Size: entry.Size, Created: created}
	a.links[link.PublicHandle] = link

	linkContent.Lock()
	linkContent.items[link.PublicHandle] = a.content[handle]
	linkContent.Unlock()

	return link, nil
}

func (a *fakeAccount) Unshare(_ context.Context, handle string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.revoked++
	delete(a.shared, handle)
	delete(a.links, "ph-"+handle)

	return nil
}

var linkContent = struct {
	sync.Mutex
	items map[string][]byte
}{items: map[string][]byte{}}

func (a *fakeAccount) Import(_ context.Context, parent string, links []mega.FileLink) ([]mega.Entry, error) {
	a.mu.Lock()
	a.imports++
	fail := a.failImport
	a.mu.Unlock()

	if fail {
		return nil, errors.New("import boom")
	}

	linkContent.Lock()
	defer linkContent.Unlock()

	var out []mega.Entry

	for _, link := range links {
		data, ok := linkContent.items[link.PublicHandle]
		if !ok {
			return nil, errors.New("link not found")
		}

		handle := a.addFile(parent, link.Name, data)
		entry, _ := a.Entry(handle)
		out = append(out, entry)
	}

	return out, nil
}

type fakeAccounts struct {
	items map[string]*fakeAccount
}

func (f fakeAccounts) Get(_ context.Context, id string) (mega.Client, error) {
	account, ok := f.items[id]
	if !ok {
		return nil, pool.ErrNotFound
	}

	return account, nil
}

func (f fakeAccounts) Quota(ctx context.Context, id string) (mega.Quota, error) {
	account, ok := f.items[id]
	if !ok {
		return mega.Quota{}, pool.ErrNotFound
	}

	return account.Quota(ctx)
}

func (f fakeAccounts) Report(string, error) bool { return false }

func (f fakeAccounts) List(context.Context) ([]pool.Info, error) {
	var infos []pool.Info
	for id := range f.items {
		infos = append(infos, pool.Info{ID: id, Label: "Akun " + id})
	}

	return infos, nil
}
