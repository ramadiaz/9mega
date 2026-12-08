package uploads

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"go.laravel.com/web"

	"app/handlers/library"
	"app/handlers/support"
	"app/mega"
	"app/services"
)

const archiveName = "arsip.zip"

type zipRequest struct {
	Items []struct {
		AccountID string `json:"accountId"`
		NodeID    string `json:"nodeId"`
	} `json:"items"`
}

type zipEntry struct {
	path      string
	directory bool
	handle    string
	size      int64
	modified  time.Time
	client    mega.Client
}

type zipPlan struct {
	entries []zipEntry
	used    map[string]bool
	seen    map[string]bool
}

func SafeName(name string) string {
	name = strings.Map(func(char rune) rune {
		switch {
		case char < 0x20 || char == 0x7f:
			return -1
		case char == '/' || char == '\\' || char == ':':
			return '_'
		}

		return char
	}, name)

	name = strings.TrimSpace(strings.ReplaceAll(name, "..", "_"))

	if name == "" || name == "." {
		return "berkas"
	}

	return name
}

func (p *zipPlan) unique(dir, name string, directory bool) string {
	name = SafeName(name)

	extension := ""
	stem := name

	if !directory {
		if extension = path.Ext(name); extension == name {
			extension = ""
		}

		stem = strings.TrimSuffix(name, extension)
	}

	candidate := name

	for counter := 2; ; counter++ {
		full := candidate
		if dir != "" {
			full = dir + "/" + candidate
		}

		key := strings.ToLower(full)
		if !p.used[key] {
			p.used[key] = true

			return full
		}

		candidate = fmt.Sprintf("%s (%d)%s", stem, counter, extension)
	}
}

func (p *zipPlan) walk(account *library.Account, entry mega.Entry, dir string) {
	if p.seen[account.Info.ID+"/"+entry.Handle] {
		return
	}

	p.seen[account.Info.ID+"/"+entry.Handle] = true

	modified := time.Time{}
	if entry.Timestamp > 0 {
		modified = time.Unix(entry.Timestamp, 0).UTC()
	}

	full := p.unique(dir, entry.Name, entry.Kind == mega.KindFolder)

	if entry.Kind == mega.KindFile {
		p.entries = append(p.entries, zipEntry{path: full, handle: entry.Handle, size: entry.Size, modified: modified, client: account.Client})

		return
	}

	p.entries = append(p.entries, zipEntry{path: full + "/", directory: true, modified: modified})

	children := account.Children(entry.Handle)
	slices.SortStableFunc(children, func(left, right mega.Entry) int {
		return library.NaturalCompare(left.Name, right.Name)
	})

	for _, child := range children {
		p.walk(account, child, full)
	}
}

func Zip(r *web.Request) *web.Response {
	body, bad := support.Body[zipRequest](r)
	if bad != nil {
		return bad
	}

	if len(body.Items) == 0 {
		return web.Abortf(http.StatusUnprocessableEntity, "Pilih minimal satu item")
	}

	accounts := services.From(r).Pool
	loaded := map[string]*library.Account{}
	plan := &zipPlan{used: map[string]bool{}, seen: map[string]bool{}}

	for _, item := range body.Items {
		if item.AccountID == "" || item.NodeID == "" {
			return web.Abortf(http.StatusUnprocessableEntity, "Item yang dipilih tidak valid")
		}

		account, ok := loaded[item.AccountID]
		if !ok {
			var failed *web.Response

			account, failed = library.One(r, accounts, item.AccountID)
			if failed != nil {
				return failed
			}

			loaded[item.AccountID] = account
		}

		entry, found := account.Entry(item.NodeID)
		if !found || !library.IsNode(entry) {
			return web.Abortf(http.StatusNotFound, "Berkas tidak ditemukan")
		}

		plan.walk(account, entry, "")
	}

	ctx := r.Context()

	return web.Stream(func(w io.Writer) error {
		return writeArchive(ctx, w, plan.entries)
	}).
		WithHeader("Content-Type", "application/zip").
		WithHeader("Content-Disposition", ContentDisposition("attachment", archiveName)).
		WithHeader("X-Content-Type-Options", "nosniff").
		WithHeader("Cache-Control", "no-store")
}

func writeArchive(ctx context.Context, w io.Writer, entries []zipEntry) error {
	archive := zip.NewWriter(w)

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}

		header := &zip.FileHeader{Name: entry.path, Method: zip.Store, Modified: entry.modified}

		target, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}

		if !entry.directory && entry.size > 0 {
			if err := copyEntry(ctx, target, entry); err != nil {
				return err
			}
		}

		if err := archive.Flush(); err != nil {
			return err
		}
	}

	return archive.Close()
}

func copyEntry(ctx context.Context, target io.Writer, entry zipEntry) error {
	source, err := openGuarded(ctx, entry.client, entry.handle, 0, 0)
	if err != nil {
		return err
	}

	defer source.Close()

	return pump(target, source, entry.size)
}
