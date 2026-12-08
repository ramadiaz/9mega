package routes

import (
	"go.laravel.com/routing"

	"app/handlers/accounts"
	"app/handlers/events"
	"app/handlers/files"
	"app/handlers/integrations"
	"app/handlers/jobs"
	"app/handlers/transfers"
	"app/handlers/uploads"
)

var Registrars = []func(protected *routing.Router){
	accounts.Register,
	files.Register,
	uploads.Register,
	jobs.Register,
	events.Register,
	transfers.Register,
	integrations.Register,
}
