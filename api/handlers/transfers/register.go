package transfers

import (
	"errors"
	"net/http"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/support"
	"app/pool"
	"app/services"
	"app/transfer"
)

type request struct {
	Operation string             `json:"operation"`
	Items     []transfer.NodeRef `json:"items"`
	Target    transfer.Target    `json:"target"`
}

type response struct {
	JobID *string `json:"jobId"`
	Done  bool    `json:"done"`
}

func Register(protected *routing.Router) {
	protected.Post("/files/transfer", Store).Timeout(0)
}

func Store(r *web.Request) *web.Response {
	body, bad := support.Body[request](r)
	if bad != nil {
		return bad
	}

	if body.Operation != transfer.OperationMove && body.Operation != transfer.OperationCopy {
		return web.Abortf(http.StatusUnprocessableEntity, "Operation must be move or copy")
	}

	if len(body.Items) == 0 {
		return web.Abortf(http.StatusUnprocessableEntity, "Pilih minimal satu item")
	}

	if body.Target.AccountID == "" {
		return web.Abortf(http.StatusUnprocessableEntity, "Destination account is required")
	}

	transfers := services.From(r).Transfers
	transfers.Restore(r)

	jobID, done, err := transfers.Run(r, body.Operation, body.Items, body.Target)
	if err != nil {
		if errors.Is(err, pool.ErrNotFound) {
			return web.Abortf(http.StatusNotFound, "Account not found")
		}

		var failure *transfer.Failure
		if errors.As(err, &failure) && failure.Invalid {
			return web.Abortf(http.StatusUnprocessableEntity, "%s", failure.Message)
		}

		if errors.As(err, &failure) {
			return web.Abortf(http.StatusBadGateway, "%s", failure.Message)
		}

		return web.Fail(err)
	}

	result := response{Done: done}
	if jobID != "" {
		result.JobID = &jobID
	}

	return web.JSON(result)
}
