package integrations

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/catalog"
	"app/handlers/library"
	"app/handlers/support"
	"app/handlers/uploads"
	"app/models"
	"app/services"
)

const sessionTTL = 6 * time.Hour

type session struct {
	clientID   string
	externalID string
	path       string
	mime       string
	capturedAt int64
	pending    *uploads.Pending
	expiresAt  time.Time
}

type sessions struct {
	mu    sync.Mutex
	byID  map[string]*session
	byKey map[string]string
}

var live = &sessions{byID: map[string]*session{}, byKey: map[string]string{}}

func keyOf(clientID, externalID string) string {
	return clientID + "\x00" + externalID
}

func (s *sessions) sweepLocked() {
	now := time.Now()

	for id, item := range s.byID {
		if now.After(item.expiresAt) {
			delete(s.byID, id)
			delete(s.byKey, keyOf(item.clientID, item.externalID))
			item.pending.Cancel(http.ErrAbortHandler)
		}
	}
}

func (s *sessions) put(id string, item *session) (*session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sweepLocked()

	if existing, ok := s.byKey[keyOf(item.clientID, item.externalID)]; ok {
		return s.byID[existing], false
	}

	s.byID[id] = item
	s.byKey[keyOf(item.clientID, item.externalID)] = id

	return item, true
}

func (s *sessions) get(id, clientID string) (*session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.byID[id]
	if !ok || item.clientID != clientID {
		return nil, false
	}

	return item, true
}

func (s *sessions) take(id, clientID string) (*session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.byID[id]
	if !ok || item.clientID != clientID {
		return nil, false
	}

	delete(s.byID, id)
	delete(s.byKey, keyOf(item.clientID, item.externalID))

	return item, true
}

func registerDirect(device *routing.Router) {
	device.Post("/files/{externalId}/init", Init)
	device.Patch("/uploads/{sessionId}", Progress)
	device.Post("/uploads/{sessionId}/complete", Complete)
	device.Delete("/uploads/{sessionId}", Cancel)
	device.Get("/files/{externalId}/direct", Direct)
}

type initBody struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	CapturedAt int64  `json:"capturedAt"`
	MimeType   string `json:"mimeType"`
}

type completeBody struct {
	Completion string `json:"completion"`
	Key        string `json:"key"`
	Nonce      string `json:"nonce"`
	MAC        string `json:"mac"`
}

func Init(r *web.Request) *web.Response {
	client, _ := ClientFrom(r)

	externalID := r.PathValue("externalId")
	if !externalIDPattern.MatchString(externalID) {
		return web.Abortf(http.StatusUnprocessableEntity, "External id must be 1 to 128 letters, digits, dots, dashes or underscores")
	}

	body, bad := support.Body[initBody](r)
	if bad != nil {
		return bad
	}

	existing, found, err := findFile(r, client.ID, externalID)
	if err != nil {
		return web.Fail(err)
	}

	if found {
		return web.JSON(map[string]any{"duplicate": true, "file": viewOf(existing)})
	}

	segments, err := segmentsOf(client.RootPath + "/" + body.Path)
	if err != nil {
		return web.Abortf(http.StatusUnprocessableEntity, "%s", err.Error())
	}

	pending, err := uploads.Begin(r, body.Name, body.Size, segments, suffixOf(externalID))
	if err != nil {
		status, message := uploads.StatusOf(err)

		return web.Abortf(status, "%s", message)
	}

	mime := strings.TrimSpace(body.MimeType)

	id := newID()

	item, created := live.put(id, &session{
		clientID:   client.ID,
		externalID: externalID,
		path:       strings.Join(segments, "/"),
		mime:       mime,
		capturedAt: body.CapturedAt,
		pending:    pending,
		expiresAt:  time.Now().Add(sessionTTL),
	})
	if !created {
		pending.Cancel(http.ErrAbortHandler)

		return web.Abortf(http.StatusConflict, "An upload for this file is already in progress")
	}

	return web.JSON(map[string]any{
		"duplicate": false,
		"sessionId": id,
		"uploadUrl": item.pending.UploadURL,
		"name":      item.pending.Stored.Name,
		"expiresAt": item.expiresAt.Unix(),
	}).WithStatus(http.StatusCreated)
}

func Progress(r *web.Request) *web.Response {
	client, _ := ClientFrom(r)

	item, ok := live.get(r.PathValue("sessionId"), client.ID)
	if !ok {
		return web.Abortf(http.StatusNotFound, "Upload session not found")
	}

	body, bad := support.Body[struct {
		BytesDone int64 `json:"bytesDone"`
	}](r)
	if bad != nil {
		return bad
	}

	item.pending.Progress(body.BytesDone)

	return support.OK()
}

func Complete(r *web.Request) *web.Response {
	client, _ := ClientFrom(r)

	item, ok := live.take(r.PathValue("sessionId"), client.ID)
	if !ok {
		return web.Abortf(http.StatusNotFound, "Upload session not found")
	}

	body, bad := support.Body[completeBody](r)
	if bad != nil {
		item.pending.Cancel(http.ErrAbortHandler)

		return bad
	}

	stored, err := item.pending.Complete(r, body.Completion, body.Key, body.Nonce, body.MAC)
	if err != nil {
		status, message := uploads.StatusOf(err)

		return web.Abortf(status, "%s", message)
	}

	mime := item.mime
	if mime == "" {
		mime = catalog.MimeOf(stored.Name)
	}

	file := models.IntegrationFile{
		ClientID:   client.ID,
		ExternalID: item.externalID,
		AccountID:  stored.AccountID,
		NodeID:     stored.Entry.Handle,
		Path:       item.path,
		Name:       stored.Name,
		Size:       stored.Entry.Size,
		MimeType:   mime,
		CapturedAt: item.capturedAt,
	}

	if err := model.Create(r, &file); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"file": viewOf(file), "duplicate": false}).WithStatus(http.StatusCreated)
}

func Cancel(r *web.Request) *web.Response {
	client, _ := ClientFrom(r)

	if item, ok := live.take(r.PathValue("sessionId"), client.ID); ok {
		item.pending.Cancel(http.ErrAbortHandler)
	}

	return support.OK()
}

func Direct(r *web.Request) *web.Response {
	client, _ := ClientFrom(r)

	file, found, err := findFile(r, client.ID, r.PathValue("externalId"))
	if err != nil {
		return web.Fail(err)
	}

	if !found {
		return web.Abortf(http.StatusNotFound, "File not found")
	}

	accounts := services.From(r).Pool

	mega, err := accounts.Get(r, file.AccountID)
	if err != nil {
		return library.Fail(accounts, file.AccountID, err)
	}

	entry, exists := mega.Entry(file.NodeID)
	if !exists {
		return web.Abortf(http.StatusNotFound, "File not found")
	}

	return uploads.DirectInfo(r, accounts, file.AccountID, mega, entry)
}
