package uploads

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/catalog"
	"app/handlers/library"
	"app/handlers/support"
	"app/mega"
	"app/models"
	"app/services"
	"app/transfer"
)

const (
	directSessionTTL = 6 * time.Hour
	directKeyBytes   = 16
	directNonceBytes = 8
	directMACBytes   = 8
)

type directSession struct {
	id        string
	name      string
	size      int64
	target    target
	job       *transfer.Handle
	release   func()
	expiresAt time.Time
}

type directSessions struct {
	mu       sync.Mutex
	sessions map[string]*directSession
}

func newDirectSessions() *directSessions {
	return &directSessions{sessions: map[string]*directSession{}}
}

func (d *directSessions) put(session *directSession) {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now()

	for id, existing := range d.sessions {
		if now.After(existing.expiresAt) {
			delete(d.sessions, id)
			existing.release()
			existing.job.Finish(errors.New("sesi unggahan kedaluwarsa"))
		}
	}

	d.sessions[session.id] = session
}

func (d *directSessions) get(id string) (*directSession, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	session, ok := d.sessions[id]
	if ok && time.Now().After(session.expiresAt) {
		delete(d.sessions, id)
		session.release()
		session.job.Finish(errors.New("sesi unggahan kedaluwarsa"))

		return nil, false
	}

	return session, ok
}

func (d *directSessions) take(id string) (*directSession, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	session, ok := d.sessions[id]
	if ok {
		delete(d.sessions, id)
	}

	return session, ok
}

type directHandlers struct {
	uploader *uploader
	sessions *directSessions
}

type initBody struct {
	Account string `json:"account"`
	Folder  string `json:"folder"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
}

type progressBody struct {
	BytesDone int64 `json:"bytesDone"`
}

type completeBody struct {
	Completion string `json:"completion"`
	Key        string `json:"key"`
	Nonce      string `json:"nonce"`
	MAC        string `json:"mac"`
}

func (d *directHandlers) register(protected *routing.Router) {
	protected.Post("/upload/direct/init", d.Init)
	protected.Patch("/upload/direct/{sessionId}", d.Progress)
	protected.Post("/upload/direct/{sessionId}/complete", d.Complete)
	protected.Delete("/upload/direct/{sessionId}", d.Cancel)
	protected.Get("/files/{accountId}/{nodeId}/direct", DirectDownload)
	protected.Post("/files/zip/plan", ZipPlan)
}

func (d *directHandlers) Init(r *web.Request) *web.Response {
	body, bad := support.Body[initBody](r)
	if bad != nil {
		return bad
	}

	name, invalid := validName(body.Name)
	if invalid != nil {
		return web.Abortf(invalid.status, "%s", invalid.message)
	}

	if body.Size < 0 {
		return web.Abortf(http.StatusUnprocessableEntity, "Ukuran berkas tidak valid")
	}

	account := strings.TrimSpace(body.Account)
	if account == "" {
		return web.Abortf(http.StatusUnprocessableEntity, "Akun tujuan wajib diisi")
	}

	accounts := services.From(r).Pool

	settings, err := loadSettings(r)
	if err != nil {
		return web.Fail(err)
	}

	var (
		destination target
		release     func()
	)

	if account == "auto" {
		var failed *failure

		destination, release, failed = d.uploader.automatic(r, accounts, settings, body.Size)
		if failed != nil {
			return web.Abortf(failed.status, "%s", failed.message)
		}
	} else {
		var failed *failure

		destination, release, failed = d.uploader.specific(r, accounts, settings, account, strings.TrimSpace(body.Folder), body.Size)
		if failed != nil {
			return web.Abortf(failed.status, "%s", failed.message)
		}
	}

	ticket, err := destination.client.PrepareUpload(r, body.Size)
	if err != nil {
		release()

		return library.Fail(accounts, destination.accountID, err)
	}

	job := services.From(r).Transfers.Start(context.WithoutCancel(r), transfer.Spec{
		Operation:   "upload",
		Title:       name,
		BytesTotal:  body.Size,
		ItemsTotal:  1,
		TargetLabel: destination.label,
	})

	session := &directSession{
		id:        job.ID(),
		name:      name,
		size:      body.Size,
		target:    destination,
		job:       job,
		release:   release,
		expiresAt: time.Now().Add(directSessionTTL),
	}

	d.sessions.put(session)

	return web.JSON(map[string]any{
		"sessionId":    session.id,
		"accountId":    destination.accountID,
		"accountLabel": destination.label,
		"uploadUrl":    ticket.URL,
		"jobId":        job.ID(),
	})
}

func (d *directHandlers) Progress(r *web.Request) *web.Response {
	session, ok := d.sessions.get(r.PathValue("sessionId"))
	if !ok {
		return web.Abortf(http.StatusNotFound, "Sesi unggahan tidak ditemukan")
	}

	body, bad := support.Body[progressBody](r)
	if bad != nil {
		return bad
	}

	session.job.SetBytes(min(max(body.BytesDone, 0), session.size))

	return support.OK()
}

func (d *directHandlers) Complete(r *web.Request) *web.Response {
	session, ok := d.sessions.take(r.PathValue("sessionId"))
	if !ok {
		return web.Abortf(http.StatusNotFound, "Sesi unggahan tidak ditemukan")
	}

	defer session.release()

	body, bad := support.Body[completeBody](r)
	if bad != nil {
		session.job.Finish(&transfer.Failure{Message: "Isi permintaan tidak valid"})

		return bad
	}

	finished, err := decodeFinished(body)
	if err != nil {
		session.job.Finish(&transfer.Failure{Message: err.Error(), Err: err})

		return web.Abortf(http.StatusUnprocessableEntity, "%s", err.Error())
	}

	accounts := services.From(r).Pool

	entry, err := session.target.client.FinishUpload(r, session.target.parent, session.name, finished)
	if err != nil {
		session.job.Finish(&transfer.Failure{Message: "Gagal menyelesaikan unggahan ke MEGA", Err: err})

		return library.Fail(accounts, session.target.accountID, err)
	}

	accounts.InvalidateQuota(session.target.accountID)
	session.job.SetBytes(session.size)
	session.job.ItemDone()
	session.job.Finish(nil)

	return web.JSON(map[string]any{
		"item": catalog.ItemOf(session.target.accountID, session.target.label, entry, session.target.client.RootHandle()),
	})
}

func (d *directHandlers) Cancel(r *web.Request) *web.Response {
	session, ok := d.sessions.take(r.PathValue("sessionId"))
	if !ok {
		return support.OK()
	}

	session.release()
	session.job.Finish(context.Canceled)

	return support.OK()
}

func decodeFinished(body completeBody) (mega.FinishedUpload, error) {
	finished := mega.FinishedUpload{Completion: strings.TrimSpace(body.Completion)}

	if finished.Completion == "" {
		return finished, errors.New("Token penyelesaian unggahan kosong")
	}

	var err error

	if finished.Key, err = decodeSized(body.Key, directKeyBytes); err != nil {
		return finished, errors.New("Kunci berkas tidak valid")
	}

	if finished.Nonce, err = decodeSized(body.Nonce, directNonceBytes); err != nil {
		return finished, errors.New("Nonce berkas tidak valid")
	}

	if finished.MAC, err = decodeSized(body.MAC, directMACBytes); err != nil {
		return finished, errors.New("MAC berkas tidak valid")
	}

	return finished, nil
}

func decodeSized(raw string, size int) ([]byte, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(strings.TrimSpace(raw), "="))
	if err != nil {
		return nil, err
	}

	if len(decoded) != size {
		return nil, errors.New("panjang tidak sesuai")
	}

	return decoded, nil
}

func loadSettings(ctx context.Context) (models.SettingsData, error) {
	return models.LoadSettings(ctx)
}
