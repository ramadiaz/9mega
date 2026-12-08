package uploads

import (
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func Register(protected *routing.Router) {
	protected.Get("/files/{accountId}/{nodeId}/download", Download).Timeout(0)
	protected.Post("/files/zip", Zip).Timeout(0)

	raw := protected.Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Timeout(0)
	shared = newUploader()
	uploads := shared
	raw.Handle("POST /upload", uploads)

	direct := &directHandlers{uploader: uploads, sessions: newDirectSessions()}
	direct.register(protected)
}
