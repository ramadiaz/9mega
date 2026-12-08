package uploads

import (
	"io"
	"net/http"
	"strconv"

	"go.laravel.com/web"

	"app/catalog"
	"app/handlers/library"
	"app/mega"
	"app/services"
)

func Download(r *web.Request) *web.Response {
	accounts := services.From(r).Pool
	accountID := r.PathValue("accountId")

	client, err := accounts.Get(r, accountID)
	if err != nil {
		return library.Fail(accounts, accountID, err)
	}

	entry, found := client.Entry(r.PathValue("nodeId"))
	if !found {
		return web.Abortf(http.StatusNotFound, "Berkas tidak ditemukan")
	}

	if entry.Kind != mega.KindFile {
		return web.Abortf(http.StatusBadRequest, "Folder tidak bisa diunduh langsung, unduh sebagai ZIP")
	}

	span, partial, err := ParseRange(r.Header.Get("Range"), entry.Size)
	if err != nil {
		return web.Fail(&web.Error{
			Status:  http.StatusRequestedRangeNotSatisfiable,
			Message: "Rentang byte yang diminta tidak valid",
			Header:  http.Header{"Content-Range": {UnsatisfiedRange(entry.Size)}},
		})
	}

	contentType := catalog.MimeOf(entry.Name)

	disposition := "attachment"
	if wantsInline(r) && InlineSafe(contentType) {
		disposition = "inline"
	}

	var source io.ReadCloser

	if r.Method != http.MethodHead && span.Length > 0 {
		source, err = openGuarded(r, client, entry.Handle, span.Start, span.Length)
		if err != nil {
			return library.Fail(accounts, accountID, err)
		}

		r.OnFinish(func() { _ = source.Close() })
	}

	res := web.Stream(func(w io.Writer) error {
		if source == nil {
			return nil
		}

		defer source.Close()

		return pump(w, source, span.Length)
	}).
		WithHeader("Content-Type", contentType).
		WithHeader("Content-Length", strconv.FormatInt(span.Length, 10)).
		WithHeader("Content-Disposition", ContentDisposition(disposition, entry.Name)).
		WithHeader("Accept-Ranges", "bytes").
		WithHeader("X-Content-Type-Options", "nosniff").
		WithHeader("Cache-Control", "private, no-cache")

	if partial {
		res = res.WithStatus(http.StatusPartialContent).WithHeader("Content-Range", ContentRange(span, entry.Size))
	}

	return res
}

func wantsInline(r *web.Request) bool {
	switch r.URL.Query().Get("inline") {
	case "1", "true":
		return true
	}

	return false
}
