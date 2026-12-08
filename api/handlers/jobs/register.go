package jobs

import (
	"net/http"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/support"
	"app/services"
)

func Register(protected *routing.Router) {
	protected.Get("/jobs", Index)
	protected.Post("/jobs/clear", Clear)
	protected.Delete("/jobs/{id}", Cancel)
}

func Index(r *web.Request) *web.Response {
	transfers := services.From(r).Transfers
	transfers.Restore(r)

	return web.JSON(map[string]any{"jobs": transfers.List()})
}

func Cancel(r *web.Request) *web.Response {
	transfers := services.From(r).Transfers
	transfers.Restore(r)

	if !transfers.Cancel(r.PathValue("id")) {
		return web.Abortf(http.StatusNotFound, "Transfer tidak ditemukan")
	}

	return support.OK()
}

func Clear(r *web.Request) *web.Response {
	transfers := services.From(r).Transfers
	transfers.Restore(r)
	transfers.Clear()

	return support.OK()
}
