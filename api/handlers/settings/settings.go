package settings

import (
	"net/http"
	"slices"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/support"
	"app/models"
	rules "app/routing"
)

func Register(route *routing.Router) {
	route.Get("/settings", Show)
	route.Put("/settings", Update)
}

func Show(r *web.Request) *web.Response {
	data, err := models.LoadSettings(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(data)
}

func Update(r *web.Request) *web.Response {
	body, bad := support.Body[models.SettingsData](r)
	if bad != nil {
		return bad
	}

	if !rules.Valid(body.RoutingStrategy) {
		return web.Abortf(http.StatusUnprocessableEntity, "Strategi routing tidak dikenal")
	}

	if body.ReserveBytes < 0 {
		return web.Abortf(http.StatusUnprocessableEntity, "Ruang cadangan tidak boleh negatif")
	}

	body.ExcludedAccountIDs = unique(body.ExcludedAccountIDs)

	if err := models.SaveSettings(r, body); err != nil {
		return web.Fail(err)
	}

	return web.JSON(body)
}

func unique(ids []string) []string {
	result := make([]string, 0, len(ids))

	for _, id := range ids {
		if id != "" && !slices.Contains(result, id) {
			result = append(result, id)
		}
	}

	return result
}
