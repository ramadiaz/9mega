package testsupport

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sort"
	"sync"
	"sync/atomic"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"app/mega"
	"app/pool"
	"app/services"
)

var ErrExpiredSession = fmt.Errorf("ESID: %w", mega.ESID)

type Dialer struct {
	mu       sync.Mutex
	accounts map[string]*registration
	logins   int
	restores int
}

type registration struct {
	password string
	factor   string
	client   *Client
}

func NewDialer() *Dialer {
	return &Dialer{accounts: map[string]*registration{}}
}

func (d *Dialer) AddAccount(email, password, handle string) *Client {
	d.mu.Lock()
	defer d.mu.Unlock()

	client := NewClient(handle, email)
	d.accounts[email] = &registration{password: password, client: client}

	return client
}

func (d *Dialer) RequireSecondFactor(email, code string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.accounts[email].factor = code
}

func (d *Dialer) Client(email string) *Client {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.accounts[email].client
}

func (d *Dialer) Logins() int {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.logins
}

func (d *Dialer) Restores() int {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.restores
}

func (d *Dialer) Login(_ context.Context, email, password, secondFactor string) (mega.Client, mega.Session, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	registered, ok := d.accounts[email]
	if !ok || registered.password != password {
		return nil, mega.Session{}, mega.ENOENT
	}

	if registered.factor != "" {
		if secondFactor == "" {
			return nil, mega.Session{}, mega.EMFAREQUIRED
		}

		if secondFactor != registered.factor {
			return nil, mega.Session{}, mega.EKEY
		}
	}

	d.logins++
	registered.client.Heal()

	return registered.client, sessionOf(registered.client), nil
}

func (d *Dialer) Restore(_ context.Context, email string, _ mega.Session) (mega.Client, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	registered, ok := d.accounts[email]
	if !ok {
		return nil, mega.ENOENT
	}

	d.restores++

	if err := registered.client.failure(); err != nil {
		return nil, err
	}

	return registered.client, nil
}

func sessionOf(client *Client) mega.Session {
	return mega.Session{SessionID: "sid-" + client.handle, MasterKey: bytes.Repeat([]byte{7}, 16)}
}

func WithDialer(dialer mega.Dialer) laraveltest.Option {
	return laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		original := options.Services

		options.Services = func(env *config.Env, app *laravel.App) any {
			built := original(env, app).(*services.Services)
			built.Pool = pool.New(pool.Config{Dialer: dialer, Store: pool.DBStore{}, Vault: built.Vault})

			return built
		}
	})
}

type Client struct {
	handle string
	email  string
	root   string
	trash  string

	mu       sync.Mutex
	entries  map[string]*record
	next     int
	clock    int64
	quota    mega.Quota
	quotaSet bool
	fail     error
	closed   bool
	listener func()

	QuotaCalls   atomic.Int32
	EntriesCalls atomic.Int32
}

type record struct {
	entry  mega.Entry
	data   []byte
	origin string
	link   string
}

var links = struct {
	sync.Mutex
	items map[string][]byte
	next  int
}{items: map[string][]byte{}}

func NewClient(handle, email string) *Client {
	client := &Client{
		handle:  handle,
		email:   email,
		root:    "root-" + handle,
		trash:   "trash-" + handle,
		entries: map[string]*record{},
		clock:   1_700_000_000,
	}

	client.entries[client.root] = &record{entry: mega.Entry{Handle: client.root, Name: "Cloud Drive", Kind: mega.KindRoot}}
	client.entries[client.trash] = &record{entry: mega.Entry{Handle: client.trash, Name: "Rubbish Bin", Kind: mega.KindTrash}}

	return client
}

func (c *Client) tick() int64 {
	c.clock++

	return c.clock
}

func (c *Client) newHandle() string {
	c.next++

	return fmt.Sprintf("%s-n%d", c.handle, c.next)
}

func (c *Client) failure() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.fail
}

func (c *Client) FailWith(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.fail = err
}

func (c *Client) Heal() {
	c.FailWith(nil)
}

func (c *Client) SetQuota(quota mega.Quota) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.quota = quota
	c.quotaSet = true
}

func (c *Client) Closed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.closed
}

func (c *Client) Notify() {
	c.mu.Lock()
	listener := c.listener
	c.mu.Unlock()

	if listener != nil {
		listener()
	}
}

func (c *Client) AddFolder(parent, name string) string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.insert(parent, name, mega.KindFolder, nil, 0)
}

func (c *Client) AddFile(parent, name string, data []byte, timestamp int64) string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.insert(parent, name, mega.KindFile, data, timestamp)
}

func (c *Client) insert(parent, name string, kind mega.Kind, data []byte, timestamp int64) string {
	if parent == "" {
		parent = c.root
	}

	if timestamp == 0 {
		timestamp = c.tick()
	}

	handle := c.newHandle()
	entry := mega.Entry{Handle: handle, ParentHandle: parent, Name: name, Kind: kind, Timestamp: timestamp}

	if kind == mega.KindFile {
		entry.Size = int64(len(data))
	}

	c.entries[handle] = &record{entry: entry, data: append([]byte(nil), data...)}

	return handle
}

func (c *Client) SetFavorite0(handle string, favorite bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.entries[handle].entry.Favorite = favorite
}

func (c *Client) Has(handle string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, ok := c.entries[handle]

	return ok
}

func (c *Client) Content(handle string) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]byte(nil), c.entries[handle].data...)
}

func (c *Client) Handle() string      { return c.handle }
func (c *Client) Email() string       { return c.email }
func (c *Client) RootHandle() string  { return c.root }
func (c *Client) TrashHandle() string { return c.trash }

func (c *Client) OnChange(listener func()) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.listener = listener
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.closed = true

	return nil
}

func (c *Client) Quota(context.Context) (mega.Quota, error) {
	c.QuotaCalls.Add(1)

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.fail != nil {
		return mega.Quota{}, c.fail
	}

	if c.quotaSet {
		return c.quota, nil
	}

	var used uint64

	for _, item := range c.entries {
		if item.entry.Kind == mega.KindFile {
			used += uint64(item.entry.Size)
		}
	}

	return mega.Quota{Plan: "Free", SpaceUsed: used, SpaceTotal: 20 << 30}, nil
}

func (c *Client) Entries(context.Context) ([]mega.Entry, error) {
	c.EntriesCalls.Add(1)

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.fail != nil {
		return nil, c.fail
	}

	all := make([]mega.Entry, 0, len(c.entries))
	for _, item := range c.entries {
		all = append(all, item.entry)
	}

	sort.Slice(all, func(i, j int) bool { return all[i].Handle < all[j].Handle })

	return all, nil
}

func (c *Client) Entry(handle string) (mega.Entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, ok := c.entries[handle]
	if !ok {
		return mega.Entry{}, false
	}

	return item.entry, true
}

func (c *Client) movable(handle string) (*record, error) {
	if c.fail != nil {
		return nil, c.fail
	}

	item, ok := c.entries[handle]
	if !ok {
		return nil, mega.ENOENT
	}

	if item.entry.Kind != mega.KindFile && item.entry.Kind != mega.KindFolder {
		return nil, mega.EARGS
	}

	return item, nil
}

func (c *Client) container(handle string) error {
	item, ok := c.entries[handle]
	if !ok {
		return mega.ENOENT
	}

	if item.entry.Kind == mega.KindFile {
		return mega.EARGS
	}

	return nil
}

func (c *Client) CreateFolder(_ context.Context, parent, name string) (mega.Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.fail != nil {
		return mega.Entry{}, c.fail
	}

	if name == "" {
		return mega.Entry{}, mega.EARGS
	}

	if err := c.container(parent); err != nil {
		return mega.Entry{}, err
	}

	handle := c.insert(parent, name, mega.KindFolder, nil, 0)

	return c.entries[handle].entry, nil
}

func (c *Client) Rename(_ context.Context, handle, name string) (mega.Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, err := c.movable(handle)
	if err != nil {
		return mega.Entry{}, err
	}

	item.entry.Name = name

	return item.entry, nil
}

func (c *Client) SetFavorite(_ context.Context, handle string, favorite bool) (mega.Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, err := c.movable(handle)
	if err != nil {
		return mega.Entry{}, err
	}

	item.entry.Favorite = favorite

	return item.entry, nil
}

func (c *Client) under(handle, ancestor string) bool {
	for step := 0; step <= len(c.entries); step++ {
		if handle == ancestor {
			return true
		}

		item, ok := c.entries[handle]
		if !ok {
			return false
		}

		handle = item.entry.ParentHandle
	}

	return false
}

func (c *Client) Move(_ context.Context, handle, parent string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, err := c.movable(handle)
	if err != nil {
		return err
	}

	if err := c.container(parent); err != nil {
		return err
	}

	if c.under(parent, handle) {
		return mega.ECIRCULAR
	}

	if parent == c.trash {
		item.origin = item.entry.ParentHandle
	}

	item.entry.ParentHandle = parent

	return nil
}

func (c *Client) CopyWithin(_ context.Context, handle, parent string) (mega.Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, err := c.movable(handle)
	if err != nil {
		return mega.Entry{}, err
	}

	if err := c.container(parent); err != nil {
		return mega.Entry{}, err
	}

	if c.under(parent, handle) {
		return mega.Entry{}, mega.ECIRCULAR
	}

	return c.copyTree(item, parent), nil
}

func (c *Client) copyTree(source *record, parent string) mega.Entry {
	handle := c.newHandle()
	entry := source.entry
	entry.Handle = handle
	entry.ParentHandle = parent
	entry.Shared = false
	entry.Timestamp = c.tick()

	c.entries[handle] = &record{entry: entry, data: append([]byte(nil), source.data...)}

	if source.entry.Kind == mega.KindFolder {
		var children []*record

		for _, candidate := range c.entries {
			if candidate.entry.ParentHandle == source.entry.Handle {
				children = append(children, candidate)
			}
		}

		for _, child := range children {
			c.copyTree(child, handle)
		}
	}

	return entry
}

func (c *Client) Trash(ctx context.Context, handle string) error {
	c.mu.Lock()
	inTrash := c.fail == nil && c.entries[handle] != nil && c.under(handle, c.trash)
	c.mu.Unlock()

	if inTrash {
		return nil
	}

	return c.Move(ctx, handle, c.trash)
}

func (c *Client) Restore(_ context.Context, handle string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, err := c.movable(handle)
	if err != nil {
		return err
	}

	if !c.under(handle, c.trash) {
		return mega.EARGS
	}

	target := c.root

	if destination, ok := c.entries[item.origin]; ok && destination.entry.Kind != mega.KindFile && !c.under(item.origin, c.trash) {
		target = item.origin
	}

	item.entry.ParentHandle = target
	item.origin = ""

	return nil
}

func (c *Client) Destroy(_ context.Context, handle string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, err := c.movable(handle); err != nil {
		return err
	}

	for candidate := range c.entries {
		if candidate != handle && c.under(candidate, handle) {
			delete(c.entries, candidate)
		}
	}

	delete(c.entries, handle)

	return nil
}

func (c *Client) Share(_ context.Context, handle string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, err := c.movable(handle)
	if err != nil {
		return "", err
	}

	item.entry.Shared = true

	kind := "file"
	if item.entry.Kind == mega.KindFolder {
		kind = "folder"
	}

	return fmt.Sprintf("https://mega.nz/%s/%s#key", kind, handle), nil
}

func (c *Client) Unshare(_ context.Context, handle string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, err := c.movable(handle)
	if err != nil {
		return err
	}

	item.entry.Shared = false

	if item.link != "" {
		links.Lock()
		delete(links.items, item.link)
		links.Unlock()
		item.link = ""
	}

	return nil
}

func (c *Client) Open(_ context.Context, handle string, offset, length int64) (io.ReadCloser, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, err := c.movable(handle)
	if err != nil {
		return nil, err
	}

	if item.entry.Kind != mega.KindFile {
		return nil, mega.EARGS
	}

	size := int64(len(item.data))
	if offset < 0 || offset > size {
		return nil, mega.ERANGE
	}

	end := size
	if length > 0 && offset+length < size {
		end = offset + length
	}

	return io.NopCloser(bytes.NewReader(item.data[offset:end])), nil
}

func (c *Client) Upload(_ context.Context, parent, name string, size int64, body io.Reader, progress func(done int64)) (mega.Entry, error) {
	c.mu.Lock()
	failure := c.fail
	parentErr := c.container(parent)
	c.mu.Unlock()

	if failure != nil {
		return mega.Entry{}, failure
	}

	if parentErr != nil {
		return mega.Entry{}, parentErr
	}

	data, err := io.ReadAll(body)
	if err != nil {
		return mega.Entry{}, err
	}

	if size >= 0 && int64(len(data)) != size {
		return mega.Entry{}, mega.EINCOMPLETE
	}

	if progress != nil {
		progress(int64(len(data)))
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	handle := c.insert(parent, name, mega.KindFile, data, 0)

	return c.entries[handle].entry, nil
}

func (c *Client) Export(_ context.Context, handle string) (mega.FileLink, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, err := c.movable(handle)
	if err != nil {
		return mega.FileLink{}, err
	}

	if item.entry.Kind != mega.KindFile {
		return mega.FileLink{}, mega.EARGS
	}

	created := item.link == ""

	if created {
		links.Lock()
		links.next++
		item.link = fmt.Sprintf("PUB%05d", links.next)
		links.items[item.link] = append([]byte(nil), item.data...)
		links.Unlock()
		item.entry.Shared = true
	}

	return mega.FileLink{
		PublicHandle: item.link,
		Key:          bytes.Repeat([]byte{7}, 32),
		Name:         item.entry.Name,
		Size:         item.entry.Size,
		Created:      created,
	}, nil
}

func (c *Client) Import(_ context.Context, parent string, files []mega.FileLink) ([]mega.Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.fail != nil {
		return nil, c.fail
	}

	if err := c.container(parent); err != nil {
		return nil, err
	}

	out := make([]mega.Entry, 0, len(files))

	for _, file := range files {
		links.Lock()
		data, ok := links.items[file.PublicHandle]
		links.Unlock()

		if !ok {
			return nil, mega.ENOENT
		}

		handle := c.insert(parent, file.Name, mega.KindFile, data, 0)
		out = append(out, c.entries[handle].entry)
	}

	return out, nil
}

func (c *Client) PrepareUpload(context.Context, int64) (mega.UploadTicket, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.fail != nil {
		return mega.UploadTicket{}, c.fail
	}

	return mega.UploadTicket{URL: "https://storage.example.test/ul/" + c.handle}, nil
}

func (c *Client) FinishUpload(_ context.Context, parent, name string, finished mega.FinishedUpload) (mega.Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.fail != nil {
		return mega.Entry{}, c.fail
	}

	if len(finished.Key) != 16 || len(finished.Nonce) != 8 || len(finished.MAC) != 8 || finished.Completion == "" {
		return mega.Entry{}, mega.EARGS
	}

	if err := c.container(parent); err != nil {
		return mega.Entry{}, err
	}

	handle := c.insert(parent, name, mega.KindFile, nil, 0)

	return c.entries[handle].entry, nil
}

func (c *Client) DownloadInfo(_ context.Context, handle string) (mega.DownloadTicket, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, err := c.movable(handle)
	if err != nil {
		return mega.DownloadTicket{}, err
	}

	if item.entry.Kind != mega.KindFile {
		return mega.DownloadTicket{}, mega.EARGS
	}

	return mega.DownloadTicket{
		URL:  "https://storage.example.test/dl/" + handle,
		Size: item.entry.Size,
		Key:  bytes.Repeat([]byte{7}, 32),
		Name: item.entry.Name,
	}, nil
}

var _ mega.Client = (*Client)(nil)
var _ mega.Dialer = (*Dialer)(nil)
