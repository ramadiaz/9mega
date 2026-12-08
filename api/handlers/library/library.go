package library

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/catalog"
	"app/mega"
	"app/models"
	"app/pool"
	"app/services"
)

type Zone int

const (
	ZoneNone Zone = iota
	ZoneRoot
	ZoneTrash
	ZoneOther
)

type Account struct {
	Info    pool.Info
	Client  mega.Client
	Entries []mega.Entry
	Root    string
	Trash   string

	byHandle map[string]int
	children map[string][]int
	zones    map[string]Zone
}

type Snapshot struct {
	Infos    []pool.Info
	Accounts []*Account
}

func Build(info pool.Info, client mega.Client, entries []mega.Entry) *Account {
	account := &Account{
		Info:     info,
		Client:   client,
		Entries:  entries,
		Root:     client.RootHandle(),
		Trash:    client.TrashHandle(),
		byHandle: make(map[string]int, len(entries)),
		children: map[string][]int{},
		zones:    make(map[string]Zone, len(entries)),
	}

	for index, entry := range entries {
		account.byHandle[entry.Handle] = index
		account.children[entry.ParentHandle] = append(account.children[entry.ParentHandle], index)
	}

	return account
}

func (a *Account) Entry(handle string) (mega.Entry, bool) {
	index, ok := a.byHandle[handle]
	if !ok {
		return mega.Entry{}, false
	}

	return a.Entries[index], true
}

func (a *Account) Children(handle string) []mega.Entry {
	indexes := a.children[handle]
	result := make([]mega.Entry, 0, len(indexes))

	for _, index := range indexes {
		if entry := a.Entries[index]; isNode(entry) {
			result = append(result, entry)
		}
	}

	return result
}

func (a *Account) Zone(handle string) Zone {
	if zone, ok := a.zones[handle]; ok {
		return zone
	}

	walked := make([]string, 0, 8)
	zone := ZoneNone
	current := handle

	for step := 0; step <= len(a.Entries); step++ {
		if known, ok := a.zones[current]; ok {
			zone = known

			break
		}

		walked = append(walked, current)

		if current == a.Root {
			zone = ZoneRoot

			break
		}

		if current == a.Trash {
			zone = ZoneTrash

			break
		}

		entry, ok := a.Entry(current)
		if !ok {
			break
		}

		if entry.Kind == mega.KindInbox {
			zone = ZoneOther

			break
		}

		current = entry.ParentHandle
	}

	for _, visited := range walked {
		a.zones[visited] = zone
	}

	return zone
}

func (a *Account) Item(entry mega.Entry) catalog.Item {
	item := catalog.ItemOf(a.Info.ID, a.Info.Label, entry, a.Root)

	if entry.ParentHandle == a.Trash {
		item.ParentID = nil
	}

	return item
}

func (a *Account) Chain(folder string) []mega.Entry {
	var chain []mega.Entry

	current := folder

	for step := 0; step <= len(a.Entries); step++ {
		if current == a.Root || current == a.Trash || current == "" {
			break
		}

		entry, ok := a.Entry(current)
		if !ok {
			break
		}

		chain = append(chain, entry)
		current = entry.ParentHandle
	}

	for left, right := 0, len(chain)-1; left < right; left, right = left+1, right-1 {
		chain[left], chain[right] = chain[right], chain[left]
	}

	return chain
}

func isNode(entry mega.Entry) bool {
	return entry.Kind == mega.KindFile || entry.Kind == mega.KindFolder
}

func IsNode(entry mega.Entry) bool {
	return isNode(entry)
}

func List(ctx context.Context, accounts *pool.Pool) ([]pool.Info, error) {
	infos, err := accounts.List(ctx)
	if err != nil {
		return nil, err
	}

	for index, info := range infos {
		if info.Status != pool.StatusError || info.Message == pool.ExpiredMessage {
			continue
		}

		if _, err := accounts.Get(ctx, info.ID); errors.Is(err, pool.ErrExpired) {
			infos[index].Message = pool.ExpiredMessage
		}
	}

	return infos, nil
}

func Load(ctx context.Context, accounts *pool.Pool) (Snapshot, error) {
	infos, err := List(ctx, accounts)
	if err != nil {
		return Snapshot{}, err
	}

	loaded := make([]*Account, len(infos))

	var group sync.WaitGroup

	for index, info := range infos {
		if info.Status != pool.StatusReady {
			continue
		}

		group.Add(1)

		go func() {
			defer group.Done()

			account, err := open(ctx, accounts, info)
			if err != nil {
				return
			}

			loaded[index] = account
		}()
	}

	group.Wait()

	snapshot := Snapshot{Infos: infos}

	for index, account := range loaded {
		if account != nil {
			snapshot.Accounts = append(snapshot.Accounts, account)

			continue
		}

		if infos[index].Status == pool.StatusReady {
			snapshot.Infos[index].Status = pool.StatusError
			snapshot.Infos[index].Message = failureMessage(accounts, infos[index].ID)
			snapshot.Infos[index].Quota = nil
		}
	}

	return snapshot, nil
}

func failureMessage(accounts *pool.Pool, id string) string {
	if _, err := accounts.Get(context.Background(), id); errors.Is(err, pool.ErrExpired) {
		return pool.ExpiredMessage
	}

	return "Gagal menghubungi MEGA untuk akun ini"
}

func open(ctx context.Context, accounts *pool.Pool, info pool.Info) (*Account, error) {
	client, err := accounts.Get(ctx, info.ID)
	if err != nil {
		return nil, err
	}

	entries, err := client.Entries(ctx)
	if err != nil {
		accounts.Report(info.ID, err)

		return nil, err
	}

	return Build(info, client, entries), nil
}

func One(ctx context.Context, accounts *pool.Pool, id string) (*Account, *web.Response) {
	client, err := accounts.Get(ctx, id)
	if err != nil {
		return nil, Fail(accounts, id, err)
	}

	label, err := Label(ctx, id)
	if err != nil {
		return nil, Fail(accounts, id, err)
	}

	entries, err := client.Entries(ctx)
	if err != nil {
		return nil, Fail(accounts, id, err)
	}

	return Build(pool.Info{ID: id, Label: label, Email: client.Email(), Status: pool.StatusReady}, client, entries), nil
}

func Label(ctx context.Context, id string) (string, error) {
	account, err := model.Query[models.MegaAccount]().Where("id", "=", id).First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return "", pool.ErrNotFound
	}

	if err != nil {
		return "", err
	}

	return account.Label, nil
}

func Client(r *web.Request, id string) (mega.Client, string, *web.Response) {
	accounts := services.From(r).Pool

	client, err := accounts.Get(r, id)
	if err != nil {
		return nil, "", Fail(accounts, id, err)
	}

	label, err := Label(r, id)
	if err != nil {
		return nil, "", Fail(accounts, id, err)
	}

	return client, label, nil
}

func Fail(accounts *pool.Pool, id string, err error) *web.Response {
	expired := accounts.Report(id, err)

	switch {
	case expired, errors.Is(err, pool.ErrExpired):
		return web.Abortf(http.StatusConflict, "%s", pool.ExpiredMessage)
	case errors.Is(err, pool.ErrNotFound):
		return web.Abortf(http.StatusNotFound, "Akun tidak ditemukan")
	case errors.Is(err, mega.ENOENT):
		return web.Abortf(http.StatusNotFound, "Berkas tidak ditemukan")
	case errors.Is(err, mega.EEXIST):
		return web.Abortf(http.StatusConflict, "Nama sudah dipakai di folder ini")
	case errors.Is(err, mega.EOVERQUOTA), errors.Is(err, mega.EGOINGOVERQUOTA):
		return web.Abortf(http.StatusInsufficientStorage, "Kuota MEGA akun ini penuh")
	case errors.Is(err, mega.EARGS), errors.Is(err, mega.ECIRCULAR):
		return web.Abortf(http.StatusUnprocessableEntity, "Operasi ini tidak bisa dilakukan pada item tersebut")
	case errors.Is(err, mega.ERATELIMIT), errors.Is(err, mega.ETOOMANY):
		return web.Abortf(http.StatusTooManyRequests, "MEGA membatasi permintaan, coba lagi sebentar lagi")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return web.Fail(err)
	}

	return web.Abortf(http.StatusBadGateway, "Gagal menghubungi MEGA")
}

func NaturalCompare(left, right string) int {
	a := strings.ToLower(left)
	b := strings.ToLower(right)

	i, j := 0, 0

	for i < len(a) && j < len(b) {
		if isDigit(a[i]) && isDigit(b[j]) {
			startA, startB := i, j

			for i < len(a) && isDigit(a[i]) {
				i++
			}

			for j < len(b) && isDigit(b[j]) {
				j++
			}

			runA := strings.TrimLeft(a[startA:i], "0")
			runB := strings.TrimLeft(b[startB:j], "0")

			if len(runA) != len(runB) {
				return compareInt(len(runA), len(runB))
			}

			if cmp := strings.Compare(runA, runB); cmp != 0 {
				return cmp
			}

			continue
		}

		if a[i] != b[j] {
			return compareInt(int(a[i]), int(b[j]))
		}

		i++
		j++
	}

	if cmp := compareInt(len(a)-i, len(b)-j); cmp != 0 {
		return cmp
	}

	return strings.Compare(left, right)
}

func isDigit(char byte) bool {
	return char >= '0' && char <= '9'
}

func compareInt(left, right int) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	}

	return 0
}

func SortByName(items []catalog.Item) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Directory != items[j].Directory {
			return items[i].Directory
		}

		if cmp := NaturalCompare(items[i].Name, items[j].Name); cmp != 0 {
			return cmp < 0
		}

		return items[i].AccountID+items[i].ID < items[j].AccountID+items[j].ID
	})
}

func SortByRecent(items []catalog.Item) {
	stamp := func(item catalog.Item) int64 {
		if item.Timestamp == nil {
			return -1
		}

		return *item.Timestamp
	}

	sort.SliceStable(items, func(i, j int) bool {
		if stamp(items[i]) != stamp(items[j]) {
			return stamp(items[i]) > stamp(items[j])
		}

		if cmp := NaturalCompare(items[i].Name, items[j].Name); cmp != 0 {
			return cmp < 0
		}

		return items[i].AccountID+items[i].ID < items[j].AccountID+items[j].ID
	})
}

func Collect(accounts []*Account, keep func(*Account, mega.Entry) bool) []catalog.Item {
	items := []catalog.Item{}

	for _, account := range accounts {
		for _, entry := range account.Entries {
			if isNode(entry) && keep(account, entry) {
				items = append(items, account.Item(entry))
			}
		}
	}

	return items
}
