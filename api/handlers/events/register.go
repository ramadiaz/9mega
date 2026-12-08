package events

import (
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/services"
)

const PingInterval = 25 * time.Second

type treeEvent struct {
	AccountID string `json:"accountId"`
}

func Register(protected *routing.Router) {
	protected.Get("/events", Stream).Timeout(0)
}

func Stream(r *web.Request) *web.Response {
	transfers := services.From(r).Transfers
	transfers.Restore(r)

	jobs, stopJobs := transfers.Subscribe()
	trees, stopTrees := transfers.SubscribeTree()
	snapshot := transfers.List()

	response := web.EventStream{
		KeepAlive:       time.Hour,
		WithoutEndEvent: true,
		Stream: func(send func(web.Event) error) error {
			defer stopJobs()
			defer stopTrees()

			for index := len(snapshot) - 1; index >= 0; index-- {
				if err := send(web.Event{Name: "job", Data: snapshot[index]}); err != nil {
					return err
				}
			}

			ticker := time.NewTicker(PingInterval)
			defer ticker.Stop()

			for {
				var err error

				select {
				case <-r.Done():
					return nil
				case job := <-jobs:
					err = send(web.Event{Name: "job", Data: job})
				case accountID := <-trees:
					err = send(web.Event{Name: "tree", Data: treeEvent{AccountID: accountID}})
				case <-ticker.C:
					err = send(web.Event{Name: "ping", Data: "{}"})
				}

				if err != nil {
					return nil
				}
			}
		},
	}.Response()

	response.Header.Set("X-Accel-Buffering", "no")
	response.Header.Set("Content-Encoding", "identity")

	return response
}
