package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"

	"app/mega"
	"app/pool"
)

const (
	OperationMove = "move"
	OperationCopy = "copy"
)

type Failure struct {
	Message string
	Invalid bool
	Err     error
}

func (f *Failure) Error() string {
	if f.Err != nil {
		return f.Message + ": " + f.Err.Error()
	}

	return f.Message
}

func (f *Failure) Unwrap() error {
	return f.Err
}

func invalid(format string, args ...any) *Failure {
	return &Failure{Message: fmt.Sprintf(format, args...), Invalid: true}
}

type plan struct {
	account mega.Client
	id      string
	entry   mega.Entry
	files   []mega.Entry
	index   map[string][]mega.Entry
	bytes   int64
	count   int
}

func (m *Manager) accountsOrFail() (Accounts, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.accounts == nil {
		return nil, &Failure{Message: "Layanan akun belum siap"}
	}

	return m.accounts, nil
}

func (m *Manager) Run(ctx context.Context, operation string, items []NodeRef, target Target) (string, bool, error) {
	if operation != OperationMove && operation != OperationCopy {
		return "", false, invalid("Operasi tidak dikenal")
	}

	if len(items) == 0 {
		return "", false, invalid("Pilih minimal satu item")
	}

	accounts, err := m.accountsOrFail()
	if err != nil {
		return "", false, err
	}

	destination, err := accounts.Get(ctx, target.AccountID)
	if err != nil {
		return "", false, m.accountFailure(accounts, target.AccountID, err)
	}

	parent := destination.RootHandle()
	if target.FolderID != nil && *target.FolderID != "" {
		parent = *target.FolderID

		folder, found := destination.Entry(parent)
		if !found || (folder.Kind != mega.KindFolder && folder.Kind != mega.KindRoot) {
			return "", false, invalid("Folder tujuan tidak ditemukan")
		}
	}

	clients := map[string]mega.Client{target.AccountID: destination}
	seen := map[NodeRef]bool{}
	unique := make([]NodeRef, 0, len(items))

	for _, item := range items {
		if item.AccountID == "" || item.NodeID == "" {
			return "", false, invalid("Item tidak valid")
		}

		if seen[item] {
			continue
		}

		seen[item] = true

		client, ok := clients[item.AccountID]
		if !ok {
			client, err = accounts.Get(ctx, item.AccountID)
			if err != nil {
				return "", false, m.accountFailure(accounts, item.AccountID, err)
			}

			clients[item.AccountID] = client
		}

		entry, found := client.Entry(item.NodeID)
		if !found || (entry.Kind != mega.KindFile && entry.Kind != mega.KindFolder) {
			return "", false, invalid("Item tidak ditemukan")
		}

		if item.AccountID == target.AccountID && entry.Kind == mega.KindFolder && within(client, parent, item.NodeID) {
			return "", false, invalid("Folder tidak bisa dipindahkan atau disalin ke dalam dirinya sendiri")
		}

		unique = append(unique, item)
	}

	items = unique

	crossing := false

	for _, item := range items {
		if item.AccountID != target.AccountID {
			crossing = true
		}
	}

	if !crossing {
		if err := m.runWithin(ctx, accounts, destination, target.AccountID, operation, items, parent); err != nil {
			return "", false, err
		}

		return "", true, nil
	}

	plans := make([]*plan, 0, len(items))

	var totalBytes int64

	totalItems := 0

	for _, item := range items {
		if item.AccountID == target.AccountID {
			plans = append(plans, &plan{account: destination, id: item.AccountID, entry: mustEntry(destination, item.NodeID), count: 1})
			totalItems++

			continue
		}

		client := clients[item.AccountID]

		entries, err := client.Entries(ctx)
		if err != nil {
			return "", false, m.accountFailure(accounts, item.AccountID, err)
		}

		next := buildPlan(client, item, entries)
		plans = append(plans, next)
		totalBytes += next.bytes
		totalItems += next.count
	}

	labels := m.labels(ctx, accounts)
	sourceLabel := sourceLabelOf(items, target.AccountID, labels)

	spec := Spec{
		Operation:   operation,
		Title:       title(operation, plans),
		BytesTotal:  totalBytes,
		ItemsTotal:  totalItems,
		SourceLabel: sourceLabel,
		TargetLabel: labelOf(labels, target.AccountID),
	}

	handle := m.Start(context.WithoutCancel(ctx), spec)

	if shortage := m.shortage(ctx, accounts, target.AccountID, totalBytes); shortage != nil {
		handle.Finish(shortage)

		return handle.ID(), false, nil
	}

	m.running.Add(1)

	go func() {
		defer m.running.Done()

		handle.Finish(m.execute(handle, accounts, destination, target.AccountID, operation, plans, parent))
	}()

	return handle.ID(), false, nil
}

func mustEntry(client mega.Client, handle string) mega.Entry {
	entry, _ := client.Entry(handle)

	return entry
}

func within(client mega.Client, handle, ancestor string) bool {
	for steps := 0; handle != "" && steps < 10000; steps++ {
		if handle == ancestor {
			return true
		}

		entry, found := client.Entry(handle)
		if !found {
			return false
		}

		handle = entry.ParentHandle
	}

	return false
}

func buildPlan(client mega.Client, item NodeRef, entries []mega.Entry) *plan {
	built := &plan{account: client, id: item.AccountID, index: map[string][]mega.Entry{}}

	for _, entry := range entries {
		if entry.Kind == mega.KindFile || entry.Kind == mega.KindFolder {
			built.index[entry.ParentHandle] = append(built.index[entry.ParentHandle], entry)
		}
	}

	built.entry = mustEntry(client, item.NodeID)

	var walk func(entry mega.Entry)

	walk = func(entry mega.Entry) {
		if entry.Kind == mega.KindFile {
			built.bytes += entry.Size
			built.count++

			return
		}

		children := built.index[entry.Handle]
		if len(children) == 0 {
			built.count++
		}

		for _, child := range children {
			walk(child)
		}
	}

	walk(built.entry)

	return built
}

func (m *Manager) labels(ctx context.Context, accounts Accounts) map[string]string {
	result := map[string]string{}

	infos, err := accounts.List(ctx)
	if err != nil {
		return result
	}

	for _, info := range infos {
		label := info.Label
		if label == "" {
			label = info.Email
		}

		result[info.ID] = label
	}

	return result
}

func labelOf(labels map[string]string, id string) string {
	if label, ok := labels[id]; ok && label != "" {
		return label
	}

	return id
}

func sourceLabelOf(items []NodeRef, targetID string, labels map[string]string) string {
	names := []string{}
	seen := map[string]bool{}

	for _, item := range items {
		if seen[item.AccountID] {
			continue
		}

		seen[item.AccountID] = true
		names = append(names, labelOf(labels, item.AccountID))
	}

	return strings.Join(names, ", ")
}

func title(operation string, plans []*plan) string {
	verb := "Memindahkan"
	if operation == OperationCopy {
		verb = "Menyalin"
	}

	if len(plans) == 1 {
		return fmt.Sprintf("%s %s", verb, plans[0].entry.Name)
	}

	return fmt.Sprintf("%s %d item", verb, len(plans))
}

func (m *Manager) shortage(ctx context.Context, accounts Accounts, accountID string, bytes int64) error {
	if bytes <= 0 {
		return nil
	}

	quota, err := accounts.Quota(ctx, accountID)
	if err != nil || quota.SpaceTotal == 0 {
		return nil
	}

	free := int64(0)
	if quota.SpaceTotal > quota.SpaceUsed {
		free = int64(quota.SpaceTotal - quota.SpaceUsed)
	}

	if free < bytes {
		return &Failure{Message: "Kuota akun tujuan tidak cukup untuk menampung berkas ini"}
	}

	return nil
}

func (m *Manager) accountFailure(accounts Accounts, id string, err error) error {
	accounts.Report(id, err)

	if errors.Is(err, pool.ErrNotFound) {
		return &Failure{Message: "Akun tidak ditemukan", Err: pool.ErrNotFound}
	}

	var failure *Failure
	if errors.As(err, &failure) {
		return err
	}

	_, message := outcome(err)

	return &Failure{Message: *message}
}

func (m *Manager) runWithin(ctx context.Context, accounts Accounts, client mega.Client, accountID, operation string, items []NodeRef, parent string) error {
	for _, item := range items {
		var err error

		if operation == OperationMove {
			err = client.Move(ctx, item.NodeID, parent)
		} else {
			_, err = client.CopyWithin(ctx, item.NodeID, parent)
		}

		if err != nil {
			accounts.Report(accountID, err)

			if errors.Is(err, context.Canceled) {
				return err
			}

			return &Failure{Message: "Gagal memproses \"" + nameOf(client, item.NodeID) + "\" di MEGA", Err: err}
		}
	}

	return nil
}

func nameOf(client mega.Client, handle string) string {
	entry, _ := client.Entry(handle)

	return entry.Name
}

type countingReader struct {
	ctx    context.Context
	reader io.Reader
	add    func(int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}

	n, err := c.reader.Read(p)
	if n > 0 {
		c.add(int64(n))
	}

	return n, err
}

type runner struct {
	manager     *Manager
	handle      *Handle
	accounts    Accounts
	destination mega.Client
	targetID    string
	move        bool
}

func (m *Manager) execute(handle *Handle, accounts Accounts, destination mega.Client, targetID, operation string, plans []*plan, parent string) error {
	run := &runner{manager: m, handle: handle, accounts: accounts, destination: destination, targetID: targetID, move: operation == OperationMove}
	ctx := handle.Context()

	for _, item := range plans {
		if err := ctx.Err(); err != nil {
			return err
		}

		if item.index == nil {
			var err error

			if run.move {
				err = destination.Move(ctx, item.entry.Handle, parent)
			} else {
				_, err = destination.CopyWithin(ctx, item.entry.Handle, parent)
			}

			if err != nil {
				return run.failure(targetID, item.entry.Name, err)
			}

			handle.ItemDone()

			continue
		}

		if err := run.entry(item, parent, item.entry); err != nil {
			return err
		}
	}

	return nil
}

func (r *runner) entry(item *plan, parent string, entry mega.Entry) error {
	ctx := r.handle.Context()

	if err := ctx.Err(); err != nil {
		return err
	}

	if entry.Kind == mega.KindFile {
		return r.files(item, parent, []mega.Entry{entry})
	}

	created, err := r.destination.CreateFolder(ctx, parent, entry.Name)
	if err != nil {
		return r.failure(r.targetID, entry.Name, err)
	}

	children := item.index[entry.Handle]

	var files []mega.Entry

	for _, child := range children {
		if child.Kind == mega.KindFile {
			files = append(files, child)
		}
	}

	if err := r.files(item, created.Handle, files); err != nil {
		return err
	}

	for _, child := range children {
		if child.Kind == mega.KindFile {
			continue
		}

		if err := r.entry(item, created.Handle, child); err != nil {
			return err
		}
	}

	if len(children) == 0 {
		r.handle.ItemDone()
	}

	if r.move {
		if err := item.account.Trash(ctx, entry.Handle); err != nil {
			return r.failure(item.id, entry.Name, err)
		}
	}

	return nil
}

func (r *runner) files(item *plan, parent string, entries []mega.Entry) error {
	if len(entries) == 0 {
		return nil
	}

	ctx := r.handle.Context()

	var (
		links    []mega.FileLink
		linked   []mega.Entry
		fallback []mega.Entry
	)

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			r.revoke(item, linked, links)

			return err
		}

		link, err := item.account.Export(ctx, entry.Handle)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				r.revoke(item, linked, links)

				return err
			}

			log.Printf("transfer: export %q gagal, jatuh ke jalur stream: %v", entry.Name, err)

			fallback = append(fallback, entry)

			continue
		}

		if link.Name == "" {
			link.Name = entry.Name
		}

		links = append(links, link)
		linked = append(linked, entry)
	}

	if len(links) > 0 {
		_, err := r.destination.Import(ctx, parent, links)

		r.revoke(item, linked, links)

		switch {
		case err == nil:
			for _, entry := range linked {
				r.handle.AddBytes(entry.Size)
				r.handle.ItemDone()
			}

			if err := r.trashSources(item, linked); err != nil {
				return err
			}
		case errors.Is(err, context.Canceled):
			return err
		default:
			log.Printf("transfer: import %d berkas gagal, jatuh ke jalur stream: %v", len(links), err)

			fallback = append(fallback, linked...)
		}
	}

	for _, entry := range fallback {
		if err := r.stream(item, parent, entry); err != nil {
			return err
		}
	}

	return nil
}

func (r *runner) revoke(item *plan, entries []mega.Entry, links []mega.FileLink) {
	ctx := context.WithoutCancel(r.handle.Context())

	for index, link := range links {
		if !link.Created {
			continue
		}

		if err := item.account.Unshare(ctx, entries[index].Handle); err != nil {
			log.Printf("transfer: gagal mencabut tautan %q: %v", entries[index].Name, err)
		}
	}
}

func (r *runner) trashSources(item *plan, entries []mega.Entry) error {
	if !r.move {
		return nil
	}

	for _, entry := range entries {
		if err := item.account.Trash(r.handle.Context(), entry.Handle); err != nil {
			return r.failure(item.id, entry.Name, err)
		}
	}

	return nil
}

func (r *runner) stream(item *plan, parent string, entry mega.Entry) error {
	ctx := r.handle.Context()

	reader, err := item.account.Open(ctx, entry.Handle, 0, 0)
	if err != nil {
		return r.failure(item.id, entry.Name, err)
	}

	defer reader.Close()

	body := &countingReader{ctx: ctx, reader: reader, add: r.handle.AddBytes}

	if _, err := r.destination.Upload(ctx, parent, entry.Name, entry.Size, body, nil); err != nil {
		return r.failure(r.targetID, entry.Name, err)
	}

	r.handle.ItemDone()

	return r.trashSources(item, []mega.Entry{entry})
}

func (r *runner) failure(accountID, name string, err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}

	r.accounts.Report(accountID, err)

	if pool.IsExpired(err) {
		return &Failure{Message: pool.ExpiredMessage, Err: err}
	}

	suffix := ""
	if r.move {
		suffix = "; sumber tidak dihapus"
	}

	return &Failure{Message: "Gagal memproses \"" + name + "\"" + suffix, Err: err}
}
