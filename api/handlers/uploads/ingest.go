package uploads

import (
	"context"
	"net/http"
	"path"
	"strings"
	"sync"

	"go.laravel.com/web"

	"app/handlers/library"
	"app/mega"
	"app/models"
	"app/services"
	"app/transfer"
)

var shared *uploader

type Stored struct {
	Client    mega.Client
	AccountID string
	Label     string
	Name      string
	Entry     mega.Entry
}

func Ingest(w http.ResponseWriter, request *http.Request, name string, folder []string, suffix string) (Stored, error) {
	ctx := request.Context()

	name, bad := validName(name)
	if bad != nil {
		return Stored{}, bad
	}

	size := request.ContentLength
	if size < 0 {
		return Stored{}, rejected(http.StatusLengthRequired, "File size is required")
	}

	accounts := services.From(ctx).Pool

	settings, err := models.LoadSettings(ctx)
	if err != nil {
		return Stored{}, failureOf(web.Fail(err))
	}

	destination, release, bad := shared.automatic(ctx, accounts, settings, size)
	if bad != nil {
		return Stored{}, bad
	}

	defer release()

	parent, stored, err := shared.place(ctx, destination.client, folder, name, suffix)
	if err != nil {
		return Stored{}, failureOf(library.Fail(accounts, destination.accountID, err))
	}

	destination.parent = parent

	entry, bad := shared.transmit(ctx, accounts, destination, w, request, stored, size)
	if bad != nil {
		return Stored{}, bad
	}

	return Stored{Client: destination.client, AccountID: destination.accountID, Label: destination.label, Name: stored, Entry: entry}, nil
}

func StatusOf(err error) (int, string) {
	if bad, ok := err.(*failure); ok {
		return bad.status, bad.message
	}

	return http.StatusInternalServerError, "Server Error"
}

func (u *uploader) place(ctx context.Context, client mega.Client, segments []string, name, suffix string) (string, string, error) {
	u.placement.Lock()
	defer u.placement.Unlock()

	entries, err := client.Entries(ctx)
	if err != nil {
		return "", "", err
	}

	folders := map[string]map[string]string{}
	taken := map[string]map[string]bool{}

	for _, entry := range entries {
		if entry.ParentHandle == "" {
			continue
		}

		if taken[entry.ParentHandle] == nil {
			taken[entry.ParentHandle] = map[string]bool{}
		}

		taken[entry.ParentHandle][entry.Name] = true

		if entry.Kind != mega.KindFolder {
			continue
		}

		if folders[entry.ParentHandle] == nil {
			folders[entry.ParentHandle] = map[string]string{}
		}

		folders[entry.ParentHandle][entry.Name] = entry.Handle
	}

	parent := client.RootHandle()

	for _, segment := range segments {
		handle, found := folders[parent][segment]
		if !found {
			created, err := client.CreateFolder(ctx, parent, segment)
			if err != nil {
				return "", "", err
			}

			handle = created.Handle
		}

		parent = handle
	}

	if taken[parent][name] && suffix != "" {
		extension := path.Ext(name)
		name = strings.TrimSuffix(name, extension) + "-" + suffix + extension
	}

	return parent, name, nil
}

type Pending struct {
	Stored    Stored
	UploadURL string

	size    int64
	parent  string
	name    string
	client  mega.Client
	job     *transfer.Handle
	release func()
	once    sync.Once
}

func Begin(ctx context.Context, name string, size int64, folder []string, suffix string) (*Pending, error) {
	name, bad := validName(name)
	if bad != nil {
		return nil, bad
	}

	if size < 0 {
		return nil, rejected(http.StatusUnprocessableEntity, "Invalid file size")
	}

	accounts := services.From(ctx).Pool

	settings, err := models.LoadSettings(ctx)
	if err != nil {
		return nil, failureOf(web.Fail(err))
	}

	destination, release, bad := shared.automatic(ctx, accounts, settings, size)
	if bad != nil {
		return nil, bad
	}

	parent, stored, err := shared.place(ctx, destination.client, folder, name, suffix)
	if err != nil {
		release()

		return nil, failureOf(library.Fail(accounts, destination.accountID, err))
	}

	ticket, err := destination.client.PrepareUpload(ctx, size)
	if err != nil {
		release()

		return nil, failureOf(library.Fail(accounts, destination.accountID, err))
	}

	job := services.From(ctx).Transfers.Start(context.WithoutCancel(ctx), transfer.Spec{
		Operation:   "upload",
		Title:       stored,
		BytesTotal:  size,
		ItemsTotal:  1,
		TargetLabel: destination.label,
	})

	return &Pending{
		Stored:    Stored{Client: destination.client, AccountID: destination.accountID, Label: destination.label, Name: stored},
		UploadURL: ticket.URL,
		size:      size,
		parent:    parent,
		name:      stored,
		client:    destination.client,
		job:       job,
		release:   release,
	}, nil
}

func (p *Pending) Progress(done int64) {
	p.job.SetBytes(min(max(done, 0), p.size))
}

func (p *Pending) Complete(ctx context.Context, completion, key, nonce, mac string) (Stored, error) {
	var (
		stored Stored
		err    error
	)

	p.once.Do(func() {
		defer p.release()

		var finished mega.FinishedUpload

		finished, err = decodeFinished(completeBody{Completion: completion, Key: key, Nonce: nonce, MAC: mac})
		if err != nil {
			err = rejected(http.StatusUnprocessableEntity, err.Error())
			p.job.Finish(&transfer.Failure{Message: err.Error(), Err: err})

			return
		}

		accounts := services.From(ctx).Pool

		var entry mega.Entry

		entry, err = p.client.FinishUpload(ctx, p.parent, p.name, finished)
		if err != nil {
			p.job.Finish(&transfer.Failure{Message: "Failed to finish the upload on MEGA", Err: err})
			err = failureOf(library.Fail(accounts, p.Stored.AccountID, err))

			return
		}

		accounts.InvalidateQuota(p.Stored.AccountID)
		p.job.SetBytes(p.size)
		p.job.ItemDone()
		p.job.Finish(nil)

		stored = p.Stored
		stored.Entry = entry
	})

	return stored, err
}

func (p *Pending) Cancel(err error) {
	p.once.Do(func() {
		p.release()
		p.job.Finish(err)
	})
}
