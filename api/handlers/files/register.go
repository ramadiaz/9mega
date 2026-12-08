package files

import (
	"net/http"
	"strings"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/catalog"
	"app/handlers/library"
	"app/handlers/support"
	"app/mega"
	"app/pool"
	"app/services"
)

const (
	recentLimit = 50
	searchLimit = 200
	nameLimit   = 255
)

func Register(protected *routing.Router) {
	protected.Get("/files", Index)
	protected.Get("/files/search", Search)
	protected.Post("/files/folder", CreateFolder)
	protected.Patch("/files/{accountId}/{nodeId}", Update)
	protected.Delete("/files/{accountId}/{nodeId}", Destroy)
	protected.Post("/files/{accountId}/{nodeId}/restore", Restore)
	protected.Post("/files/{accountId}/{nodeId}/share", Share)
	protected.Delete("/files/{accountId}/{nodeId}/share", Unshare)
	protected.Post("/trash/empty", EmptyTrash)
}

type crumb struct {
	AccountID *string `json:"accountId"`
	FolderID  *string `json:"folderId"`
	Name      string  `json:"name"`
}

type listResponse struct {
	Items []catalog.Item `json:"items"`
	Path  []crumb        `json:"path"`
}

func allAccounts() crumb {
	return crumb{Name: "Semua akun"}
}

func Index(r *web.Request) *web.Response {
	query := r.URL.Query()
	view := query.Get("view")
	accountID := query.Get("account")
	folderID := query.Get("folder")

	if view == "" {
		view = "browse"
	}

	if view != "browse" && view != "trash" && view != "favorites" && view != "recent" {
		return web.Abortf(http.StatusUnprocessableEntity, "Tampilan berkas tidak dikenal")
	}

	accounts := services.From(r).Pool

	var scope []*library.Account

	if accountID != "" {
		account, bad := library.One(r, accounts, accountID)
		if bad != nil {
			return bad
		}

		scope = []*library.Account{account}
	} else {
		snapshot, err := library.Load(r, accounts)
		if err != nil {
			return web.Fail(err)
		}

		scope = snapshot.Accounts
	}

	path := []crumb{allAccounts()}

	if accountID != "" {
		id := accountID
		path = append(path, crumb{AccountID: &id, Name: scope[0].Info.Label})
	}

	items := []catalog.Item{}

	switch view {
	case "browse":
		if accountID == "" {
			for _, account := range scope {
				for _, entry := range account.Children(account.Root) {
					items = append(items, account.Item(entry))
				}
			}

			library.SortByName(items)

			break
		}

		account := scope[0]
		parent := account.Root

		if folderID != "" {
			entry, ok := account.Entry(folderID)
			if !ok || entry.Kind != mega.KindFolder || account.Zone(folderID) != library.ZoneRoot {
				return web.Abortf(http.StatusNotFound, "Folder tidak ditemukan")
			}

			parent = folderID

			for _, step := range account.Chain(folderID) {
				id, folder := accountID, step.Handle
				path = append(path, crumb{AccountID: &id, FolderID: &folder, Name: step.Name})
			}
		}

		for _, entry := range account.Children(parent) {
			items = append(items, account.Item(entry))
		}

		library.SortByName(items)
	case "trash":
		for _, account := range scope {
			for _, entry := range account.Children(account.Trash) {
				items = append(items, account.Item(entry))
			}
		}

		library.SortByName(items)
	case "favorites":
		items = library.Collect(scope, func(account *library.Account, entry mega.Entry) bool {
			return entry.Favorite && account.Zone(entry.Handle) == library.ZoneRoot
		})

		library.SortByName(items)
	case "recent":
		items = library.Collect(scope, func(account *library.Account, entry mega.Entry) bool {
			return entry.Kind == mega.KindFile && account.Zone(entry.Handle) == library.ZoneRoot
		})

		library.SortByRecent(items)

		if len(items) > recentLimit {
			items = items[:recentLimit]
		}
	}

	return web.JSON(listResponse{Items: items, Path: path})
}

func Search(r *web.Request) *web.Response {
	needle := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if needle == "" {
		return web.JSON(map[string]any{"items": []catalog.Item{}})
	}

	snapshot, err := library.Load(r, services.From(r).Pool)
	if err != nil {
		return web.Fail(err)
	}

	items := library.Collect(snapshot.Accounts, func(account *library.Account, entry mega.Entry) bool {
		return strings.Contains(strings.ToLower(entry.Name), needle) && account.Zone(entry.Handle) == library.ZoneRoot
	})

	library.SortByName(items)

	if len(items) > searchLimit {
		items = items[:searchLimit]
	}

	return web.JSON(map[string]any{"items": items})
}

type folderBody struct {
	AccountID string  `json:"accountId"`
	ParentID  *string `json:"parentId"`
	Name      string  `json:"name"`
}

func validName(raw string) (string, *web.Response) {
	name := strings.TrimSpace(raw)

	switch {
	case name == "":
		return "", web.Abortf(http.StatusUnprocessableEntity, "Nama tidak boleh kosong")
	case strings.Contains(name, "/"):
		return "", web.Abortf(http.StatusUnprocessableEntity, "Nama tidak boleh mengandung tanda /")
	case len([]rune(name)) > nameLimit:
		return "", web.Abortf(http.StatusUnprocessableEntity, "Nama terlalu panjang (maksimal 255 karakter)")
	}

	return name, nil
}

func CreateFolder(r *web.Request) *web.Response {
	body, bad := support.Body[folderBody](r)
	if bad != nil {
		return bad
	}

	if body.AccountID == "" {
		return web.Abortf(http.StatusUnprocessableEntity, "Akun tujuan wajib dipilih")
	}

	name, bad := validName(body.Name)
	if bad != nil {
		return bad
	}

	accounts := services.From(r).Pool

	client, label, bad := library.Client(r, body.AccountID)
	if bad != nil {
		return bad
	}

	parent := client.RootHandle()

	if body.ParentID != nil && *body.ParentID != "" {
		entry, ok := client.Entry(*body.ParentID)
		if !ok || entry.Kind != mega.KindFolder {
			return web.Abortf(http.StatusNotFound, "Folder tujuan tidak ditemukan")
		}

		parent = *body.ParentID
	}

	entry, err := client.CreateFolder(r, parent, name)
	if err != nil {
		return library.Fail(accounts, body.AccountID, err)
	}

	return web.JSON(map[string]any{"item": catalog.ItemOf(body.AccountID, label, entry, client.RootHandle())})
}

type updateBody struct {
	Name     *string `json:"name"`
	Favorite *bool   `json:"favorite"`
}

func node(r *web.Request) (mega.Client, string, mega.Entry, *web.Response) {
	accountID := r.PathValue("accountId")
	nodeID := r.PathValue("nodeId")

	client, label, bad := library.Client(r, accountID)
	if bad != nil {
		return nil, "", mega.Entry{}, bad
	}

	entry, ok := client.Entry(nodeID)
	if !ok || (entry.Kind != mega.KindFile && entry.Kind != mega.KindFolder) {
		return nil, "", mega.Entry{}, web.Abortf(http.StatusNotFound, "Berkas tidak ditemukan")
	}

	return client, label, entry, nil
}

func Update(r *web.Request) *web.Response {
	body, bad := support.Body[updateBody](r)
	if bad != nil {
		return bad
	}

	if body.Name == nil && body.Favorite == nil {
		return web.Abortf(http.StatusUnprocessableEntity, "Tidak ada perubahan yang dikirim")
	}

	var name string

	if body.Name != nil {
		name, bad = validName(*body.Name)
		if bad != nil {
			return bad
		}
	}

	client, label, entry, bad := node(r)
	if bad != nil {
		return bad
	}

	accounts := services.From(r).Pool
	accountID := r.PathValue("accountId")

	if body.Name != nil {
		entry, bad = apply(accounts, accountID, entry, func() (mega.Entry, error) {
			return client.Rename(r, entry.Handle, name)
		})
		if bad != nil {
			return bad
		}
	}

	if body.Favorite != nil {
		entry, bad = apply(accounts, accountID, entry, func() (mega.Entry, error) {
			return client.SetFavorite(r, entry.Handle, *body.Favorite)
		})
		if bad != nil {
			return bad
		}
	}

	return web.JSON(map[string]any{"item": catalog.ItemOf(accountID, label, entry, client.RootHandle())})
}

func apply(accounts *pool.Pool, accountID string, current mega.Entry, run func() (mega.Entry, error)) (mega.Entry, *web.Response) {
	updated, err := run()
	if err != nil {
		return current, library.Fail(accounts, accountID, err)
	}

	return updated, nil
}

func Destroy(r *web.Request) *web.Response {
	client, _, entry, bad := node(r)
	if bad != nil {
		return bad
	}

	accounts := services.From(r).Pool
	accountID := r.PathValue("accountId")

	if r.URL.Query().Get("permanent") == "1" {
		if err := client.Destroy(r, entry.Handle); err != nil {
			return library.Fail(accounts, accountID, err)
		}

		accounts.InvalidateQuota(accountID)

		return support.OK()
	}

	if err := client.Trash(r, entry.Handle); err != nil {
		return library.Fail(accounts, accountID, err)
	}

	return support.OK()
}

func Restore(r *web.Request) *web.Response {
	client, _, entry, bad := node(r)
	if bad != nil {
		return bad
	}

	if err := client.Restore(r, entry.Handle); err != nil {
		return library.Fail(services.From(r).Pool, r.PathValue("accountId"), err)
	}

	return support.OK()
}

func Share(r *web.Request) *web.Response {
	client, _, entry, bad := node(r)
	if bad != nil {
		return bad
	}

	url, err := client.Share(r, entry.Handle)
	if err != nil {
		return library.Fail(services.From(r).Pool, r.PathValue("accountId"), err)
	}

	return web.JSON(map[string]string{"url": url})
}

func Unshare(r *web.Request) *web.Response {
	client, _, entry, bad := node(r)
	if bad != nil {
		return bad
	}

	if err := client.Unshare(r, entry.Handle); err != nil {
		return library.Fail(services.From(r).Pool, r.PathValue("accountId"), err)
	}

	return support.OK()
}

type emptyBody struct {
	AccountID string `json:"accountId"`
}

func EmptyTrash(r *web.Request) *web.Response {
	var body emptyBody

	if r.ContentLength != 0 {
		parsed, bad := support.Body[emptyBody](r)
		if bad != nil {
			return bad
		}

		body = parsed
	}

	accounts := services.From(r).Pool

	if body.AccountID != "" {
		account, bad := library.One(r, accounts, body.AccountID)
		if bad != nil {
			return bad
		}

		if bad := empty(r, accounts, account); bad != nil {
			return bad
		}

		return support.OK()
	}

	snapshot, err := library.Load(r, accounts)
	if err != nil {
		return web.Fail(err)
	}

	for _, account := range snapshot.Accounts {
		if bad := empty(r, accounts, account); bad != nil {
			return bad
		}
	}

	return support.OK()
}

func empty(r *web.Request, accounts *pool.Pool, account *library.Account) *web.Response {
	children := account.Children(account.Trash)
	if len(children) == 0 {
		return nil
	}

	for _, entry := range children {
		if err := account.Client.Destroy(r, entry.Handle); err != nil {
			return library.Fail(accounts, account.Info.ID, err)
		}
	}

	accounts.InvalidateQuota(account.Info.ID)

	return nil
}
