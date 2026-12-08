package integrations

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/support"
	"app/models"
)

const nameLimit = 80

var errInvalidName = errors.New("Client name must be between 1 and 80 characters")

type createBody struct {
	Name     string `json:"name"`
	RootPath string `json:"rootPath"`
}

func Register(protected *routing.Router) {
	protected.Get("/integrations/clients", Index)
	protected.Post("/integrations/clients", Store)
	protected.Delete("/integrations/clients/{id}", Revoke)
}

func Index(r *web.Request) *web.Response {
	clients, err := model.Query[models.IntegrationClient]().WhereNull("revoked_at").OrderBy("created_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"clients": clients})
}

func Issue(ctx context.Context, rawName, rawRoot string) (models.IntegrationClient, string, error) {
	name := strings.TrimSpace(rawName)
	if name == "" || utf8.RuneCountInString(name) > nameLimit {
		return models.IntegrationClient{}, "", errInvalidName
	}

	segments, err := segmentsOf(rawRoot)
	if err != nil {
		return models.IntegrationClient{}, "", err
	}

	token, err := newToken()
	if err != nil {
		return models.IntegrationClient{}, "", err
	}

	client := models.IntegrationClient{
		ID:        newID(),
		Name:      name,
		TokenHash: hashOf(token),
		RootPath:  strings.Join(segments, "/"),
	}

	if err := model.Create(ctx, &client); err != nil {
		return models.IntegrationClient{}, "", err
	}

	return client, token, nil
}

func Store(r *web.Request) *web.Response {
	body, bad := support.Body[createBody](r)
	if bad != nil {
		return bad
	}

	client, token, err := Issue(r, body.Name, body.RootPath)
	if errors.Is(err, errInvalidName) || errors.Is(err, errInvalidPath) {
		return web.Abortf(http.StatusUnprocessableEntity, "%s", err.Error())
	}

	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"client": client, "token": token}).WithStatus(http.StatusCreated)
}

func Revoke(r *web.Request) *web.Response {
	changed, err := model.Query[models.IntegrationClient]().
		WhereEq("id", r.PathValue("id")).
		WhereNull("revoked_at").
		Update(r, db.Values{"revoked_at": time.Now()})
	if err != nil {
		return web.Fail(err)
	}

	if changed == 0 {
		return web.Abortf(http.StatusNotFound, "Integration client not found")
	}

	return support.OK()
}
