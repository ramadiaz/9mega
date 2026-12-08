package support

import (
	"net/http"

	"go.laravel.com/web"
)

func Body[T any](r *web.Request) (T, *web.Response) {
	body, err := r.JSON[T]()
	if err != nil {
		var zero T

		return zero, web.Abortf(http.StatusBadRequest, "Isi permintaan tidak valid")
	}

	return body, nil
}

func OK() *web.Response {
	return web.JSON(map[string]bool{"ok": true})
}
