package uploads

import (
	"encoding/base64"
	"net/http"

	"go.laravel.com/web"

	"app/catalog"
	"app/handlers/library"
	"app/handlers/support"
	"app/mega"
	"app/pool"
	"app/services"
)

type directDownloadResponse struct {
	URL        string `json:"url"`
	Size       int64  `json:"size"`
	Name       string `json:"name"`
	Key        string `json:"key"`
	Mime       string `json:"mime"`
	InlineSafe bool   `json:"inlineSafe"`
}

type zipPlanEntry struct {
	Path      string `json:"path"`
	AccountID string `json:"accountId"`
	NodeID    string `json:"nodeId"`
	Size      int64  `json:"size"`
	URL       string `json:"url"`
	Key       string `json:"key"`
}

func DirectDownload(r *web.Request) *web.Response {
	accounts := services.From(r).Pool
	accountID := r.PathValue("accountId")

	client, err := accounts.Get(r, accountID)
	if err != nil {
		return library.Fail(accounts, accountID, err)
	}

	entry, found := client.Entry(r.PathValue("nodeId"))
	if !found {
		return web.Abortf(http.StatusNotFound, "File not found")
	}

	if entry.Kind != mega.KindFile {
		return web.Abortf(http.StatusBadRequest, "Folders cannot be downloaded directly, download as ZIP")
	}

	return DirectInfo(r, accounts, accountID, client, entry)
}

func DirectInfo(r *web.Request, accounts *pool.Pool, accountID string, client mega.Client, entry mega.Entry) *web.Response {
	ticket, err := client.DownloadInfo(r, entry.Handle)
	if err != nil {
		return library.Fail(accounts, accountID, err)
	}

	mime := catalog.MimeOf(entry.Name)

	return web.JSON(directDownloadResponse{
		URL:        ticket.URL,
		Size:       ticket.Size,
		Name:       entry.Name,
		Key:        base64.RawURLEncoding.EncodeToString(ticket.Key),
		Mime:       mime,
		InlineSafe: InlineSafe(mime),
	}).WithHeader("Cache-Control", "no-store")
}

func ZipPlan(r *web.Request) *web.Response {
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
			return web.Abortf(http.StatusUnprocessableEntity, "Selected item is invalid")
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
			return web.Abortf(http.StatusNotFound, "File not found")
		}

		plan.walk(account, entry, "")
	}

	owners := map[string]string{}

	for id, account := range loaded {
		owners[account.Info.ID] = id
	}

	entries := make([]zipPlanEntry, 0, len(plan.entries))

	var total int64

	for _, entry := range plan.entries {
		if entry.directory {
			continue
		}

		accountID := ownerOf(loaded, entry.client)

		item := zipPlanEntry{Path: entry.path, AccountID: accountID, NodeID: entry.handle, Size: entry.size}

		if entry.size > 0 {
			ticket, err := entry.client.DownloadInfo(r, entry.handle)
			if err != nil {
				return library.Fail(accounts, accountID, err)
			}

			item.URL = ticket.URL
			item.Key = base64.RawURLEncoding.EncodeToString(ticket.Key)
		}

		total += entry.size
		entries = append(entries, item)
	}

	return web.JSON(map[string]any{"entries": entries, "totalBytes": total}).WithHeader("Cache-Control", "no-store")
}

func ownerOf(loaded map[string]*library.Account, client mega.Client) string {
	for id, account := range loaded {
		if account.Client == client {
			return id
		}
	}

	return ""
}
