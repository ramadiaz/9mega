package jobs_test

import (
	"context"
	"strings"
	"testing"

	"app/services"
	"app/tests"
	"app/transfer"
)

type jobsResponse struct {
	Jobs []transfer.Job `json:"jobs"`
}

func TestJobsRequireSession(t *testing.T) {
	client := tests.New(t)

	client.GetJSON("/api/jobs").AssertUnauthorized()
	client.DeleteJSON("/api/jobs/x").AssertUnauthorized()
	client.PostJSON("/api/jobs/clear", map[string]string{}).AssertUnauthorized()
}

func TestJobsListCancelClear(t *testing.T) {
	client := signedIn(t)
	manager := services.From(client.Context()).Transfers

	client.GetJSON("/api/jobs").AssertOK().AssertJSON(map[string]any{"jobs": []any{}})

	finished := manager.Start(context.Background(), transfer.Spec{Operation: "upload", Title: "a.txt"})
	finished.Finish(nil)
	running := manager.Start(context.Background(), transfer.Spec{Operation: "copy", Title: "b.txt"})

	list := client.GetJSON("/api/jobs").AssertOK().JSON[jobsResponse]().Jobs
	if len(list) != 2 || list[0].ID != running.ID() || list[1].ID != finished.ID() || list[0].Status != "running" {
		t.Fatalf("jobs = %+v", list)
	}

	client.DeleteJSON("/api/jobs/unknown").AssertNotFound()
	client.DeleteJSON("/api/jobs/" + running.ID()).AssertOK().AssertJSON(map[string]any{"ok": true})

	if running.Context().Err() == nil {
		t.Fatal("job not cancelled")
	}

	list = client.GetJSON("/api/jobs").AssertOK().JSON[jobsResponse]().Jobs
	if list[0].Status != "cancelled" {
		t.Fatalf("status = %s", list[0].Status)
	}

	live := manager.Start(context.Background(), transfer.Spec{Operation: "copy"})

	client.PostJSON("/api/jobs/clear", map[string]string{}).AssertOK().AssertJSON(map[string]any{"ok": true})

	list = client.GetJSON("/api/jobs").AssertOK().JSON[jobsResponse]().Jobs
	if len(list) != 1 || list[0].ID != live.ID() {
		t.Fatalf("after clear = %+v", list)
	}
}

func TestJobsJSONShape(t *testing.T) {
	client := signedIn(t)
	manager := services.From(client.Context()).Transfers
	manager.Start(context.Background(), transfer.Spec{Operation: "upload", Title: "a.txt", SourceLabel: "Satu"})

	body := client.GetJSON("/api/jobs").AssertOK().Body

	for _, key := range []string{`"bytesDone"`, `"bytesTotal"`, `"itemsDone"`, `"itemsTotal"`, `"sourceAccountLabel":"Satu"`, `"targetAccountLabel":null`, `"message":null`, `"startedAt"`, `"finishedAt":null`} {
		if !strings.Contains(body, key) {
			t.Fatalf("missing %s in %s", key, body)
		}
	}
}
