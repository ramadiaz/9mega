package uploads

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/web"

	"app/catalog"
	"app/handlers/library"
	"app/mega"
	"app/models"
	"app/pool"
	"app/routing"
	"app/services"
	"app/transfer"
)

const nameLimit = 255

type uploader struct {
	mu      sync.Mutex
	last    string
	pending map[string]int64

	placement sync.Mutex
}

func newUploader() *uploader {
	return &uploader{pending: map[string]int64{}}
}

type failure struct {
	status  int
	message string
	err     error
}

func (f *failure) Error() string {
	return f.message
}

func (f *failure) Unwrap() error {
	return f.err
}

func rejected(status int, message string) *failure {
	return &failure{status: status, message: message}
}

func failureOf(response *web.Response) *failure {
	var detail *web.Error

	message := "Gagal memproses unggahan"
	if errors.As(response.Cause(), &detail) && detail.Message != "" {
		message = detail.Message
	}

	return &failure{status: response.Status, message: message, err: response.Cause()}
}

type target struct {
	accountID string
	label     string
	parent    string
	client    mega.Client
}

func (u *uploader) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	ctx := request.Context()

	name, size, bad := readParams(request)
	if bad != nil {
		reply(w, bad.status, map[string]string{"message": bad.message})

		return
	}

	accounts := services.From(ctx).Pool

	destination, release, bad := u.resolve(ctx, accounts, request, name, size)
	if bad != nil {
		reply(w, bad.status, map[string]string{"message": bad.message})

		return
	}

	defer release()

	entry, bad := u.transmit(ctx, accounts, destination, w, request, name, size)
	if bad != nil {
		if ctx.Err() == nil {
			reply(w, bad.status, map[string]string{"message": bad.message})
		}

		return
	}

	reply(w, http.StatusOK, map[string]any{
		"item": catalog.ItemOf(destination.accountID, destination.label, entry, destination.client.RootHandle()),
	})
}

func (u *uploader) transmit(ctx context.Context, accounts *pool.Pool, destination target, w http.ResponseWriter, request *http.Request, name string, size int64) (mega.Entry, *failure) {
	job := services.From(ctx).Transfers.Start(ctx, transfer.Spec{
		Operation:   "upload",
		Title:       name,
		BytesTotal:  size,
		ItemsTotal:  1,
		TargetLabel: destination.label,
	})

	entry, bad := u.send(job, accounts, destination, request, w, name, size)
	if bad != nil {
		job.Finish(&transfer.Failure{Message: bad.message, Err: bad.err})

		return mega.Entry{}, bad
	}

	accounts.InvalidateQuota(destination.accountID)
	job.ItemDone()
	job.Finish(nil)

	return entry, nil
}

func readParams(request *http.Request) (string, int64, *failure) {
	query := request.URL.Query()

	name, bad := validName(query.Get("name"))
	if bad != nil {
		return "", 0, bad
	}

	size := request.ContentLength

	if raw := strings.TrimSpace(query.Get("size")); raw != "" {
		declared, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || declared < 0 {
			return "", 0, rejected(http.StatusUnprocessableEntity, "Invalid file size")
		}

		if request.ContentLength >= 0 && request.ContentLength != declared {
			return "", 0, rejected(http.StatusUnprocessableEntity, "File size does not match the content sent")
		}

		size = declared
	}

	if size < 0 {
		return "", 0, rejected(http.StatusLengthRequired, "File size is required")
	}

	return name, size, nil
}

func validName(raw string) (string, *failure) {
	name := strings.TrimSpace(raw)

	switch {
	case name == "":
		return "", rejected(http.StatusUnprocessableEntity, "File name cannot be empty")
	case strings.Contains(name, "/"):
		return "", rejected(http.StatusUnprocessableEntity, "File name cannot contain /")
	case strings.ContainsFunc(name, func(char rune) bool { return char < 0x20 || char == 0x7f }):
		return "", rejected(http.StatusUnprocessableEntity, "File name contains disallowed characters")
	case len([]rune(name)) > nameLimit:
		return "", rejected(http.StatusUnprocessableEntity, "File name is too long (maximum 255 characters)")
	}

	return name, nil
}

func (u *uploader) resolve(ctx context.Context, accounts *pool.Pool, request *http.Request, name string, size int64) (target, func(), *failure) {
	query := request.URL.Query()

	accountID := strings.TrimSpace(query.Get("account"))
	if accountID == "" {
		return target{}, nil, rejected(http.StatusUnprocessableEntity, "Destination account is required")
	}

	settings, err := models.LoadSettings(ctx)
	if err != nil {
		return target{}, nil, failureOf(web.Fail(err))
	}

	if accountID == "auto" {
		return u.automatic(ctx, accounts, settings, size)
	}

	return u.specific(ctx, accounts, settings, accountID, strings.TrimSpace(query.Get("folder")), size)
}

func freeOf(quota mega.Quota) int64 {
	if quota.SpaceUsed >= quota.SpaceTotal {
		return 0
	}

	return int64(quota.SpaceTotal - quota.SpaceUsed)
}

func (u *uploader) automatic(ctx context.Context, accounts *pool.Pool, settings models.SettingsData, size int64) (target, func(), *failure) {
	infos, err := accounts.List(ctx)
	if err != nil {
		return target{}, nil, failureOf(web.Fail(err))
	}

	ready := make([]pool.Info, 0, len(infos))
	for _, info := range infos {
		if info.Status == pool.StatusReady && info.Quota != nil {
			ready = append(ready, info)
		}
	}

	if len(ready) == 0 {
		return target{}, nil, rejected(http.StatusConflict, "No MEGA account is ready to use yet")
	}

	u.mu.Lock()

	candidates := make([]routing.Account, len(ready))
	for index, info := range ready {
		candidates[index] = routing.Account{ID: info.ID, Free: freeOf(*info.Quota) - u.pending[info.ID]}
	}

	chosen, ok := routing.Pick(routing.Strategy(settings.RoutingStrategy), candidates, size, settings.ReserveBytes, settings.ExcludedAccountIDs, routing.IndexOf(candidates, u.last))
	if ok {
		u.last = chosen
		u.pending[chosen] += size
	}

	u.mu.Unlock()

	if !ok {
		return target{}, nil, rejected(http.StatusInsufficientStorage, "No account has enough free space for this file")
	}

	release := u.releaser(chosen, size)

	client, err := accounts.Get(ctx, chosen)
	if err != nil {
		release()

		return target{}, nil, failureOf(library.Fail(accounts, chosen, err))
	}

	label := chosen

	for _, info := range ready {
		if info.ID == chosen {
			label = info.Label
		}
	}

	return target{accountID: chosen, label: label, parent: client.RootHandle(), client: client}, release, nil
}

func (u *uploader) specific(ctx context.Context, accounts *pool.Pool, settings models.SettingsData, accountID, folder string, size int64) (target, func(), *failure) {
	client, err := accounts.Get(ctx, accountID)
	if err != nil {
		return target{}, nil, failureOf(library.Fail(accounts, accountID, err))
	}

	label, err := library.Label(ctx, accountID)
	if err != nil {
		return target{}, nil, failureOf(library.Fail(accounts, accountID, err))
	}

	parent := client.RootHandle()

	if folder != "" && folder != "root" {
		if !isLiveFolder(client, folder) {
			return target{}, nil, rejected(http.StatusNotFound, "Destination folder not found")
		}

		parent = folder
	}

	quota, err := accounts.Quota(ctx, accountID)
	if err != nil {
		return target{}, nil, failureOf(library.Fail(accounts, accountID, err))
	}

	u.mu.Lock()

	free := freeOf(quota) - u.pending[accountID]
	fits := free >= size+max(settings.ReserveBytes, 0)

	if fits {
		u.pending[accountID] += size
	}

	u.mu.Unlock()

	if !fits {
		return target{}, nil, rejected(http.StatusInsufficientStorage, "Storage space of account "+label+" is not enough for this file")
	}

	return target{accountID: accountID, label: label, parent: parent, client: client}, u.releaser(accountID, size), nil
}

func (u *uploader) releaser(accountID string, size int64) func() {
	var once sync.Once

	return func() {
		once.Do(func() {
			u.mu.Lock()
			defer u.mu.Unlock()

			if u.pending[accountID] -= size; u.pending[accountID] <= 0 {
				delete(u.pending, accountID)
			}
		})
	}
}

func isLiveFolder(client mega.Client, handle string) bool {
	entry, ok := client.Entry(handle)
	if !ok || entry.Kind != mega.KindFolder {
		return false
	}

	root, trash := client.RootHandle(), client.TrashHandle()

	for step := 0; step < 4096; step++ {
		switch {
		case handle == root:
			return true
		case handle == trash, handle == "":
			return false
		}

		current, found := client.Entry(handle)
		if !found {
			return false
		}

		handle = current.ParentHandle
	}

	return false
}

func (u *uploader) send(job *transfer.Handle, accounts *pool.Pool, destination target, request *http.Request, w http.ResponseWriter, name string, size int64) (mega.Entry, *failure) {
	ctx := job.Context()

	control := http.NewResponseController(w)
	stop := context.AfterFunc(ctx, func() { _ = control.SetReadDeadline(time.Now()) })

	defer stop()

	body := &feed{ctx: ctx, source: request.Body, remaining: size}

	var reported int64

	entry, err := destination.client.Upload(ctx, destination.parent, name, size, body, func(done int64) {
		job.AddBytes(done - reported)
		reported = done
	})
	if err == nil {
		return entry, nil
	}

	switch {
	case ctx.Err() != nil || errors.Is(err, context.Canceled):
		return mega.Entry{}, &failure{status: http.StatusConflict, message: "Upload cancelled", err: context.Canceled}
	case body.failed != nil:
		return mega.Entry{}, &failure{status: http.StatusBadRequest, message: body.failed.Error(), err: err}
	}

	return mega.Entry{}, failureOf(library.Fail(accounts, destination.accountID, err))
}

type feed struct {
	ctx       context.Context
	source    io.Reader
	remaining int64
	failed    error
}

var (
	errShort = errors.New("Upload content is shorter than the declared size")
	errLong  = errors.New("Upload content is longer than the declared size")
	errCut   = errors.New("Upload was cut off before finishing")
)

func (f *feed) Read(p []byte) (int, error) {
	if err := f.ctx.Err(); err != nil {
		return 0, err
	}

	if f.failed != nil {
		return 0, f.failed
	}

	if f.remaining == 0 {
		var probe [1]byte

		if n, _ := f.source.Read(probe[:]); n > 0 {
			f.failed = errLong

			return 0, f.failed
		}

		return 0, io.EOF
	}

	if int64(len(p)) > f.remaining {
		p = p[:f.remaining]
	}

	n, err := f.source.Read(p)
	f.remaining -= int64(n)

	switch {
	case err == nil, n > 0 && errors.Is(err, io.EOF) && f.remaining == 0:
		return n, nil
	case errors.Is(err, io.EOF):
		f.failed = errShort

		return n, f.failed
	case err != nil:
		if f.ctx.Err() != nil {
			return n, f.ctx.Err()
		}

		f.failed = errCut

		return n, f.failed
	}

	return n, nil
}

func reply(w http.ResponseWriter, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		status, body = http.StatusInternalServerError, []byte(`{"message":"Server Error"}`)
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
