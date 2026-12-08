package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/db"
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

const (
	checkLimit = 500
	pageLimit  = 200
)

func RegisterDevice(api *routing.Router) {
	device := api.Prefix("/integrations/v1").Middleware(Bearer{})

	device.Get("/ping", Ping)
	device.Post("/files/check", Check)
	device.Get("/files", List)
	device.Get("/files/{externalId}/content", Content).Timeout(0)
	device.Delete("/files/{externalId}", Remove)
	registerDirect(device)

	raw := device.Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Timeout(0)
	raw.Handle("PUT /files/{externalId}", http.HandlerFunc(Put))
}

func Ping(r *web.Request) *web.Response {
	client, _ := ClientFrom(r)

	return web.JSON(map[string]any{
		"client":     map[string]any{"id": client.ID, "name": client.Name, "rootPath": client.RootPath},
		"apiVersion": 1,
	})
}

type checkBody struct {
	ExternalIDs []string `json:"externalIds"`
}

func Check(r *web.Request) *web.Response {
	client, _ := ClientFrom(r)

	body, bad := support.Body[checkBody](r)
	if bad != nil {
		return bad
	}

	if len(body.ExternalIDs) == 0 || len(body.ExternalIDs) > checkLimit {
		return web.Abortf(http.StatusUnprocessableEntity, "Provide between 1 and 500 external ids")
	}

	known, err := model.Query[models.IntegrationFile]().
		WhereEq("client_id", client.ID).
		WhereIn("external_id", body.ExternalIDs).
		Pluck[string](r, "external_id")
	if err != nil {
		return web.Fail(err)
	}

	if known == nil {
		known = []string{}
	}

	return web.JSON(map[string]any{"existing": known})
}

type fileView struct {
	ExternalID string `json:"externalId"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	MimeType   string `json:"mimeType"`
	CapturedAt int64  `json:"capturedAt"`
	UploadedAt int64  `json:"uploadedAt"`
}

func viewOf(file models.IntegrationFile) fileView {
	return fileView{
		ExternalID: file.ExternalID,
		Name:       file.Name,
		Path:       file.Path,
		Size:       file.Size,
		MimeType:   file.MimeType,
		CapturedAt: file.CapturedAt,
		UploadedAt: file.CreatedAt.Unix(),
	}
}

func Put(w http.ResponseWriter, request *http.Request) {
	ctx := request.Context()

	client, ok := ClientFrom(ctx)
	if !ok {
		respond(w, http.StatusUnauthorized, map[string]string{"message": "Integration token is missing or invalid"})

		return
	}

	externalID := request.PathValue("externalId")
	if !externalIDPattern.MatchString(externalID) {
		respond(w, http.StatusUnprocessableEntity, map[string]string{"message": "External id must be 1 to 128 letters, digits, dots, dashes or underscores"})

		return
	}

	existing, found, err := findFile(ctx, client.ID, externalID)
	if err != nil {
		respond(w, http.StatusInternalServerError, map[string]string{"message": "Server Error"})

		return
	}

	if found {
		respond(w, http.StatusOK, map[string]any{"file": viewOf(existing), "duplicate": true})

		return
	}

	query := request.URL.Query()

	segments, err := segmentsOf(client.RootPath + "/" + query.Get("path"))
	if err != nil {
		respond(w, http.StatusUnprocessableEntity, map[string]string{"message": err.Error()})

		return
	}

	capturedAt, _ := strconv.ParseInt(query.Get("capturedAt"), 10, 64)

	stored, err := uploads.Ingest(w, request, query.Get("name"), segments, suffixOf(externalID))
	if err != nil {
		if ctx.Err() == nil {
			status, message := uploads.StatusOf(err)
			respond(w, status, map[string]string{"message": message})
		}

		return
	}

	mime := strings.TrimSpace(query.Get("mimeType"))
	if mime == "" {
		mime = catalog.MimeOf(stored.Name)
	}

	file := models.IntegrationFile{
		ClientID:   client.ID,
		ExternalID: externalID,
		AccountID:  stored.AccountID,
		NodeID:     stored.Entry.Handle,
		Path:       strings.Join(segments, "/"),
		Name:       stored.Name,
		Size:       stored.Entry.Size,
		MimeType:   mime,
		CapturedAt: capturedAt,
	}

	if err := model.Create(context.WithoutCancel(ctx), &file); err != nil {
		if db.IsUniqueViolation(err) {
			if existing, found, lookup := findFile(ctx, client.ID, externalID); lookup == nil && found {
				respond(w, http.StatusOK, map[string]any{"file": viewOf(existing), "duplicate": true})

				return
			}
		}

		respond(w, http.StatusInternalServerError, map[string]string{"message": "Server Error"})

		return
	}

	respond(w, http.StatusCreated, map[string]any{"file": viewOf(file), "duplicate": false})
}

func findFile(ctx context.Context, clientID, externalID string) (models.IntegrationFile, bool, error) {
	file, err := model.Query[models.IntegrationFile]().
		WhereEq("client_id", clientID).
		WhereEq("external_id", externalID).
		First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return models.IntegrationFile{}, false, nil
	}

	return file, err == nil, err
}

func List(r *web.Request) *web.Response {
	client, _ := ClientFrom(r)

	limit := pageLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			return web.Abortf(http.StatusUnprocessableEntity, "Limit must be a positive number")
		}

		limit = min(parsed, pageLimit)
	}

	query := model.Query[models.IntegrationFile]().WhereEq("client_id", client.ID).OrderByDesc("id").Limit(limit + 1)

	if raw := r.URL.Query().Get("cursor"); raw != "" {
		cursor, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || cursor < 1 {
			return web.Abortf(http.StatusUnprocessableEntity, "Cursor is invalid")
		}

		query = query.WhereLt("id", cursor)
	}

	rows, err := query.Get(r)
	if err != nil {
		return web.Fail(err)
	}

	var next *string

	if len(rows) > limit {
		rows = rows[:limit]
		cursor := strconv.FormatInt(rows[len(rows)-1].ID, 10)
		next = &cursor
	}

	files := make([]fileView, 0, len(rows))
	for _, row := range rows {
		files = append(files, viewOf(row))
	}

	return web.JSON(map[string]any{"files": files, "nextCursor": next})
}

func Content(r *web.Request) *web.Response {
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

	return uploads.Serve(r, accounts, file.AccountID, mega, entry)
}

func Remove(r *web.Request) *web.Response {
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

	if _, exists := mega.Entry(file.NodeID); exists {
		if err := mega.Trash(r, file.NodeID); err != nil {
			return library.Fail(accounts, file.AccountID, err)
		}

		accounts.InvalidateQuota(file.AccountID)
	}

	if _, err := model.Query[models.IntegrationFile]().WhereEq("id", file.ID).Delete(r); err != nil {
		return web.Fail(err)
	}

	return support.OK()
}

func respond(w http.ResponseWriter, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		status, body = http.StatusInternalServerError, []byte(`{"message":"Server Error"}`)
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
